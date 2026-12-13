package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func seedAgent(t *testing.T, db *Store, username string) models.Agent {
	t.Helper()
	ctx := context.Background()
	roles, err := db.Roles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var role models.Role
	for _, candidate := range roles {
		if candidate.Name == "Developer" {
			role = candidate
		}
	}
	if role.ID == 0 {
		role = models.Role{Name: "Developer", Instructions: "build", Status: models.RoleStatusActive}
		if role.ID, err = db.SaveRole(ctx, role); err != nil {
			t.Fatal(err)
		}
	}
	agent := models.Agent{Username: username, Name: username, RoleID: role.ID, Status: models.AgentStatusActive, Harness: models.HarnessCodex, Model: "gpt", Effort: "high"}
	if agent.ID, err = db.SaveAgent(ctx, agent); err != nil {
		t.Fatal(err)
	}
	return agent
}

func TestAgentsKeepEffortAndMetadataAcrossUpdates(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	agent := seedAgent(t, db, "dev")
	agent.Effort = "xhigh"
	agent.Metadata = models.AgentMetadata{KnowledgeRoot: "/knowledge", Languages: []string{"go"}, AssignedGroups: []string{"standards"}}
	if _, err := db.SaveAgent(ctx, agent); err != nil {
		t.Fatal(err)
	}
	agents, err := db.Agents(ctx, models.AgentStatusActive)
	if err != nil || len(agents) != 1 {
		t.Fatalf("agents = %v, %v", agents, err)
	}
	got := agents[0]
	if got.Effort != "xhigh" || got.Metadata.KnowledgeRoot != "/knowledge" || got.Role.Name != "Developer" || got.Role.Instructions != "build" {
		t.Fatalf("agent = %+v", got)
	}
	if _, err := db.SaveAgent(ctx, models.Agent{ID: 404, Username: "x", Name: "x", RoleID: agent.RoleID, Status: models.AgentStatusActive, Harness: models.HarnessCodex}); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("saving a missing agent = %v", err)
	}
}

func TestAgentUsernamesAreUnique(t *testing.T) {
	db := openProjectStore(t)
	agent := seedAgent(t, db, "dev")
	twin := agent
	twin.ID = 0
	if _, err := db.SaveAgent(context.Background(), twin); !errors.Is(err, store.ErrUsernameTaken) || !errors.Is(err, store.ErrStale) {
		t.Fatalf("duplicate username = %v", err)
	}
}

func TestDeactivatedAgentsListSeparatelyAndStayInactiveWhenSavedAgain(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	agent := seedAgent(t, db, "dev")
	if err := db.SetAgentStatus(ctx, agent.ID, models.AgentStatusInactive); err != nil {
		t.Fatal(err)
	}
	agent.Name = "renamed"
	if _, err := db.SaveAgent(ctx, agent); err != nil {
		t.Fatal(err)
	}
	active, err := db.Agents(ctx, models.AgentStatusActive)
	if err != nil || len(active) != 0 {
		t.Fatalf("active = %v, %v", active, err)
	}
	inactive, err := db.Agents(ctx, models.AgentStatusInactive)
	if err != nil || len(inactive) != 1 || inactive[0].Name != "renamed" {
		t.Fatalf("inactive = %v, %v", inactive, err)
	}
	if err := db.SetAgentStatus(ctx, 404, models.AgentStatusActive); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("missing agent = %v", err)
	}
}

func TestAgentCannotLeaveOrBeDeletedWhileAnExecutionRuns(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "ONE")
	agent := seedAgent(t, db, "dev")
	seeded := seedTurn(t, db, project, agent, models.ExecutionPhaseRunning)
	if err := db.SetAgentStatus(ctx, agent.ID, models.AgentStatusInactive); !errors.Is(err, store.ErrAgentBusy) {
		t.Fatalf("deactivating a busy agent = %v", err)
	}
	if err := db.DeleteAgent(ctx, agent.ID); !errors.Is(err, store.ErrAgentBusy) {
		t.Fatalf("deleting a busy agent = %v", err)
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE executions SET phase = 'ACCEPTED', accepted_at = ? WHERE id = ?`, time.Now().UTC(), seeded.Execution); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAgentStatus(ctx, agent.ID, models.AgentStatusInactive); err != nil {
		t.Fatalf("deactivating an idle agent = %v", err)
	}
	if err := db.DeleteAgent(ctx, agent.ID); !errors.Is(err, store.ErrAgentReferenced) {
		t.Fatalf("deleting an agent with work on record = %v", err)
	}
}

func TestUnreferencedAgentsCanBeDeleted(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	agent := seedAgent(t, db, "dev")
	if err := db.DeleteAgent(ctx, agent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Agent(ctx, agent.ID); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("deleted agent = %v", err)
	}
	if err := db.DeleteAgent(ctx, agent.ID); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("deleting twice = %v", err)
	}
}

func TestAgentActivityCountsEveryTurnOfAnAgentsParticipants(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "ONE")
	busy, idle := seedAgent(t, db, "busy"), seedAgent(t, db, "idle")
	seedTurn(t, db, project, busy, models.ExecutionPhaseAccepted)
	seedTurn(t, db, project, busy, models.ExecutionPhaseFailed)
	activity, err := db.AgentActivity(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(activity) != 1 || activity[0].AgentID != busy.ID || activity[0].Runs != 2 || activity[0].LastActive.IsZero() {
		t.Fatalf("activity = %+v (idle agent %d must not appear)", activity, idle.ID)
	}
}
