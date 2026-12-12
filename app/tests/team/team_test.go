package team_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	storage "github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

// registerAgents records Team agents under the given UIDs; a participant may
// only name an agent that exists.
func registerAgents(t *testing.T, db *sql.DB, uids ...string) {
	t.Helper()
	for _, uid := range uids {
		if _, err := db.ExecContext(context.Background(), `INSERT INTO agents(uid, username, name, role, harness, configuration, updated_at)
			VALUES (?, ?, ?, 'Developer', 'Claude', '{}', '2026-12-01T00:00:00Z')`, uid, uid, uid); err != nil {
			t.Fatal(err)
		}
	}
}

// Team agent identity is independent from the native harness: multiple
// distinct agents may run on the same native provider.
func TestTeamAgentsShareHarnessWithDistinctIdentity(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "team.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	registerAgents(t, db, "agent-dev", "agent-review")
	svc := core.New(storage.NewCoordination(db), logr.Discard())
	project, err := svc.CreateProject(ctx, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	knowledge := t.TempDir()
	workspace := t.TempDir()
	created, err := svc.CreateObjective(ctx, core.ObjectiveInput{
		ProjectID: project.ID,
		Title:     "Team identity",
		Participants: []core.ParticipantInput{
			{
				Agent:         "codex",
				AgentID:       "agent-dev",
				Name:          "Alex",
				Username:      "alex",
				Role:          "Developer",
				Model:         "gpt-test",
				KnowledgeRoot: knowledge,
				Languages:     []string{"go"},
				Assigned:      []string{"skill-one"},
				Workdir:       workspace,
			},
			{
				Agent:         "codex",
				AgentID:       "agent-review",
				Name:          "Max",
				Username:      "max",
				Role:          "Reviewer",
				Model:         "Default",
				KnowledgeRoot: knowledge,
				Workdir:       workspace,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(created.Participants) != 2 {
		t.Fatalf("participants: %+v", created.Participants)
	}
	dev, err := svc.GetParticipantRecord(ctx, created.Participants["alex"])
	if err != nil {
		t.Fatal(err)
	}
	if dev.AgentID != "agent-dev" || dev.Name != "Alex" || dev.Username != "alex" ||
		dev.Role != "Developer" || dev.Agent != "CODEX" || dev.Model != "gpt-test" ||
		dev.KnowledgeRoot != knowledge || len(dev.Languages) != 1 ||
		dev.Languages[0] != "go" || len(dev.Assigned) != 1 ||
		dev.Assigned[0] != "skill-one" {
		t.Fatalf("Team configuration not persisted: %+v", dev)
	}
	reviewer, err := svc.GetParticipantRecord(ctx, created.Participants["max"])
	if err != nil {
		t.Fatal(err)
	}
	if reviewer.Agent != "CODEX" || reviewer.AgentID != "agent-review" ||
		reviewer.Role != "Reviewer" || reviewer.Username != "max" {
		t.Fatalf("wrong reviewer: %+v", reviewer)
	}
	encoded, err := json.Marshal(dev)
	if err != nil {
		t.Fatal(err)
	}
	var exposed map[string]any
	if err := json.Unmarshal(encoded, &exposed); err != nil {
		t.Fatal(err)
	}
	if exposed["role"] != "Developer" || exposed["agentId"] != "agent-dev" {
		t.Fatalf("incorrect UI JSON contract: %s", encoded)
	}
	lease, err := svc.BeginTurn(ctx, created.Participants["alex"], core.TriggerHuman, "test", "bootstrap",
		agent.Binary{Kind: agent.Codex, Path: "/bin/true"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := svc.Authenticate(ctx, lease.Token)
	if err != nil {
		t.Fatal(err)
	}
	if principal.AgentID != "agent-dev" || principal.AgentName != "Alex" ||
		principal.Agent != "CODEX" || principal.Username != "alex" {
		t.Fatalf("MCP identity lost: %+v", principal)
	}
	view, err := svc.GetObjective(ctx, principal)
	if err != nil {
		t.Fatal(err)
	}
	if view.You.AgentID != "agent-dev" || view.You.Name != "Alex" || len(view.Participants) != 2 {
		t.Fatalf("objective identity lost: %+v", view)
	}
	if err := svc.FinishTurn(ctx, lease.TurnID, core.TurnOutcome{}); err != nil {
		t.Fatal(err)
	}
}

func TestTeamAgentAssignmentsRejectDuplicates(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "dups.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	svc := core.New(storage.NewCoordination(db), logr.Discard())
	project, err := svc.CreateProject(ctx, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	registerAgents(t, db, "team-1", "team-2")
	knowledge := t.TempDir()
	base := core.ParticipantInput{
		Agent:         "claude",
		AgentID:       "team-1",
		Name:          "One",
		Username:      "one",
		Role:          "Developer",
		KnowledgeRoot: knowledge,
		Workdir:       t.TempDir(),
	}
	for _, other := range []core.ParticipantInput{
		{
			Agent:         "codex",
			AgentID:       "team-1",
			Name:          "Other",
			Username:      "two",
			Role:          "Reviewer",
			KnowledgeRoot: knowledge,
			Workdir:       t.TempDir(),
		},
		{
			Agent:         "claude",
			AgentID:       "team-2",
			Name:          "Other",
			Username:      "one",
			Role:          "Reviewer",
			KnowledgeRoot: knowledge,
			Workdir:       t.TempDir(),
		},
		{
			Agent:         "claude",
			AgentID:       "team-2",
			Name:          "Other",
			Username:      "human",
			Role:          "Reviewer",
			KnowledgeRoot: knowledge,
			Workdir:       t.TempDir(),
		},
	} {
		_, err := svc.CreateObjective(ctx, core.ObjectiveInput{
			ProjectID:    project.ID,
			Title:        "invalid assignment",
			Participants: []core.ParticipantInput{base, other},
		})
		if !errors.Is(err, erp.InvalidArgument) {
			t.Fatalf("expected rejected identity/handle: %v", err)
		}
	}
}
