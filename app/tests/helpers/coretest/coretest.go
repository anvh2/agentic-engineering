// Package coretest provisions the real runtime and collaboration services over a temporary SQLite
// database for end-to-end tests (MCP handler, adapters). It uses only the
// public trusted API, so tests exercise the same paths production does.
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
	// Runtime is the execution runtime service.
	Runtime = execruntime.Service
	// Mailbox is the collaboration mailbox service.
	Mailbox = collaboration.Service
)

// Services joins the runtime and the mailbox over one database, the surface the
// MCP endpoint and the issue workflow use in production.
type Services struct {
	*Runtime
	*Mailbox
}

// NewServices returns both services over an opened, migrated database.
func NewServices(db store.TxStore, log logr.Logger) Services {
	runtime := execruntime.New(db, log, execruntime.UsageLedger{Report: observability.RecordReport, Lost: observability.RecordLost})
	return Services{Runtime: runtime, Mailbox: collaboration.New(db, runtime, log)}
}

// Fixture is one project with two objectives. Main has a Claude reviewer and
// a Codex developer and two open tasks; Other is an unrelated objective used
// to prove scope isolation.
type Fixture struct {
	Service Services
	DB      *sql.DB
	Main    runtimeapi.CreatedObjective
	Other   runtimeapi.CreatedObjective
	// Participant ids in Main.
	Claude, Codex string
	// Participant id in Other.
	Outsider string
}

// Handles in Main.
const (
	ClaudeHandle = "claude-reviewer"
	CodexHandle  = "codex-developer"
)

// New provisions the fixture. The database is closed when the test ends.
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

// SeedExecution stores an issue with its execution and conversation, the
// owner of a generation, and returns the execution UID.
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
