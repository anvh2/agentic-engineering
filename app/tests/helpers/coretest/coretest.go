package coretest

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-logr/logr"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/memory"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability"
	storage "github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

type (
	Runtime = execruntime.Service
	Mailbox = collaboration.Service
)

type Services struct {
	Runtime
	Mailbox
}

func NewServices(db *storage.Store, log logr.Logger) Services {
	return Services{Runtime: execruntime.New(db, observability.New(db, log), memory.NewTurns(memory.New(db, log), 0), log), Mailbox: collaboration.New(db, log)}
}

type Member struct {
	Username string
	Role     string
	Harness  models.Harness
	Duty     models.Duty
	Workdir  string
}

type Execution struct {
	ID           int64
	AttemptID    int64
	IssueID      int64
	ProjectID    int64
	Participants map[string]int64
	Usernames    map[models.Duty]string
}

type Fixture struct {
	Service       Services
	Store         *storage.Store
	DB            *sql.DB
	Path          string
	Main          Execution
	Other         Execution
	Claude, Codex int64
	Outsider      int64
}

const (
	ClaudeHandle = "claude-reviewer"
	CodexHandle  = "codex-developer"
)

var seed atomic.Int64

func New(t testing.TB) *Fixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "v2.db")
	db, err := storage.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close fixture database: %v", err)
		}
	})
	store := storage.NewStore(db)
	wd := t.TempDir()
	main := SeedExecution(t, store,
		Member{
			Username: ClaudeHandle,
			Role:     "Reviewer",
			Harness:  models.HarnessClaude,
			Duty:     models.DutyReviewer,
			Workdir:  wd,
		},
		Member{
			Username: CodexHandle,
			Role:     "Developer",
			Harness:  models.HarnessCodex,
			Duty:     models.DutyAssignee,
			Workdir:  wd,
		})
	other := SeedExecution(t, store,
		Member{
			Username: "claude-developer",
			Role:     "Developer",
			Harness:  models.HarnessClaude,
			Duty:     models.DutyAssignee,
			Workdir:  wd,
		})
	return &Fixture{
		Service:  NewServices(store, logr.Discard()),
		Store:    store,
		DB:       db,
		Path:     path,
		Main:     main,
		Other:    other,
		Claude:   main.Participants[ClaudeHandle],
		Codex:    main.Participants[CodexHandle],
		Outsider: other.Participants["claude-developer"],
	}
}

func SeedAgent(t testing.TB, store *storage.Store, username, role string, harness models.Harness) int64 {
	t.Helper()
	ctx := context.Background()
	roles, err := store.Roles(ctx)
	if err != nil {
		t.Fatalf("read roles: %v", err)
	}
	var roleID int64
	for _, existing := range roles {
		if existing.Name == role {
			roleID = existing.ID
		}
	}
	if roleID == 0 {
		roleID, err = store.SaveRole(ctx, models.Role{Name: role, Instructions: "Act as " + role + ".", Status: models.RoleStatusActive})
		if err != nil {
			t.Fatalf("seed role: %v", err)
		}
	}
	agents, err := store.Agents(ctx, models.AgentStatusActive)
	if err != nil {
		t.Fatalf("read agents: %v", err)
	}
	for _, existing := range agents {
		if existing.Username == username {
			return existing.ID
		}
	}
	id, err := store.SaveAgent(ctx, models.Agent{
		Username: username,
		Name:     username,
		RoleID:   roleID,
		Status:   models.AgentStatusActive,
		Harness:  harness,
		Model:    "Default",
	})
	if err != nil {
		t.Fatalf("seed agent: %v", err)
	}
	return id
}

func SeedExecution(t testing.TB, store *storage.Store, members ...Member) Execution {
	t.Helper()
	ctx := context.Background()
	n := seed.Add(1)
	projectID, err := store.SaveProject(ctx, projectapi.Project{Project: models.Project{Name: fmt.Sprintf("Fixture %d", n), Key: "T" + strings.ToUpper(strconv.FormatInt(n, 36)),
		DeliveryPolicy: models.DeliveryPolicyKeepIsolated}})
	if err != nil {
		t.Fatalf("seed project: %v", err)
	}
	issueID, err := store.CreateIssue(ctx, models.Issue{
		ProjectID:       projectID,
		Title:           "fixture issue",
		Priority:        models.IssuePriorityNoPriority,
		Status:          models.IssueStatusTodo,
		WorkspacePolicy: models.WorkspacePolicyIsolated,
		CommitPolicy:    models.CommitPolicyNoCommits,
	})
	if err != nil {
		t.Fatalf("seed issue: %v", err)
	}
	execution, attempt, err := store.StartExecution(ctx, models.Execution{IssueID: issueID, Phase: models.ExecutionPhasePreparing}, models.ExecutionAttempt{Number: 1}, false)
	if err != nil {
		t.Fatalf("seed execution: %v", err)
	}
	out := Execution{
		ID:           execution.ID,
		AttemptID:    attempt.ID,
		IssueID:      issueID,
		ProjectID:    projectID,
		Participants: map[string]int64{},
		Usernames:    map[models.Duty]string{},
	}
	rows := make([]models.ExecutionParticipant, 0, len(members))
	for _, member := range members {
		rows = append(rows, models.ExecutionParticipant{
			ExecutionID: execution.ID,
			AgentID:     SeedAgent(t, store, member.Username, member.Role, member.Harness),
			Username:    member.Username,
			Harness:     member.Harness,
			Duty:        member.Duty,
			Workdir:     member.Workdir,
			Metadata:    models.ParticipantMetadata{AgentName: member.Username, Role: member.Role, ContextText: "bootstrap"},
		})
	}
	if err := store.SaveParticipants(ctx, rows); err != nil {
		t.Fatalf("seed participants: %v", err)
	}
	saved, err := store.Participants(ctx, execution.ID)
	if err != nil {
		t.Fatalf("read participants: %v", err)
	}
	for _, participant := range saved {
		out.Participants[participant.Username] = participant.ID
		out.Usernames[participant.Duty] = participant.Username
	}
	return out
}
