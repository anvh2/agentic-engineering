package coretest

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability"
	"github.com/go-logr/logr"

	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/store"

	storage "github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

type (
	Runtime = execruntime.Service
	Mailbox = collaboration.Service
)

type Services struct {
	*Runtime
	*Mailbox
}

func NewServices(db store.TxStore, log logr.Logger) Services {
	runtime := execruntime.New(db, log, execruntime.UsageLedger{Report: observability.RecordReport, Lost: observability.RecordLost})
	return Services{Runtime: runtime, Mailbox: collaboration.New(db, runtime, log)}
}

type Fixture struct {
	Service       Services
	DB            *sql.DB
	Main          runtimeapi.CreatedObjective
	Other         runtimeapi.CreatedObjective
	Claude, Codex string
	Outsider      string
}

const (
	ClaudeHandle = "claude-reviewer"
	CodexHandle  = "codex-developer"
)

func New(t testing.TB) *Fixture {
	t.Helper()
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "v2.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close fixture database: %v", err)
		}
	})
	svc := NewServices(storage.NewStore(db), logr.Discard())
	wd := t.TempDir()
	main, err := svc.CreateObjective(ctx, runtimeapi.ObjectiveInput{
		ExecutionUID: SeedExecution(t, db),
		Participants: []runtimeapi.ParticipantInput{{Agent: "claude", Role: "Reviewer", Workdir: wd}, {Agent: "codex", Role: "Developer", Workdir: wd}},
	})
	if err != nil {
		t.Fatal(err)
	}
	other, err := svc.CreateObjective(ctx, runtimeapi.ObjectiveInput{
		ExecutionUID: SeedExecution(t, db),
		Participants: []runtimeapi.ParticipantInput{{Agent: "claude", Role: "Developer", Workdir: wd}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &Fixture{
		Service:  svc,
		DB:       db,
		Main:     main,
		Other:    other,
		Claude:   main.Participants[ClaudeHandle],
		Codex:    main.Participants[CodexHandle],
		Outsider: other.Participants["claude-developer"],
	}
}

var executionSeed atomic.Int64

func SeedExecution(t testing.TB, db *sql.DB) string {
	t.Helper()
	n := executionSeed.Add(1)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	uid := fmt.Sprintf("execution-%d", n)
	statements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO issues(uid, issue_key, title, created_at, updated_at, record) VALUES (?, ?, ?, ?, ?, '{}')`,
			[]any{fmt.Sprintf("issue-%d", n), fmt.Sprintf("T-%d", n), "fixture issue", now, now}},
		{`INSERT INTO executions(uid, issue_id, phase, version, checkpoint, created_at, updated_at)
			SELECT ?, id, 'PREPARING', 1, '{}', ?, ? FROM issues WHERE uid = ?`, []any{uid, now, now, fmt.Sprintf("issue-%d", n)}},
		{`INSERT INTO conversations(ref_source, ref_id, created_at, updated_at)
			SELECT 'ISSUE', uid, ?, ? FROM issues WHERE uid = ?`, []any{now, now, fmt.Sprintf("issue-%d", n)}},
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement.query, statement.args...); err != nil {
			t.Fatalf("seed execution: %v", err)
		}
	}
	return uid
}
