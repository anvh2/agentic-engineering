package team_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
)

func TestTeamAgentsShareHarnessWithDistinctIdentity(t *testing.T) {
	ctx := context.Background()
	fixture := coretest.New(t)
	execution := coretest.SeedExecution(t, fixture.Store,
		coretest.Member{Username: "alex", Role: "Developer", Harness: models.HarnessCodex, Duty: models.DutyAssignee, Workdir: t.TempDir()},
		coretest.Member{Username: "max", Role: "Reviewer", Harness: models.HarnessCodex, Duty: models.DutyReviewer, Workdir: t.TempDir()},
	)
	service := coretest.NewServices(fixture.Store, logr.Discard())

	dev, err := fixture.Store.Participant(ctx, execution.Participants["alex"])
	if err != nil {
		t.Fatal(err)
	}
	reviewer, err := fixture.Store.Participant(ctx, execution.Participants["max"])
	if err != nil {
		t.Fatal(err)
	}
	if dev.AgentID == reviewer.AgentID || dev.Username != "alex" || reviewer.Username != "max" ||
		dev.Harness != models.HarnessCodex || reviewer.Harness != models.HarnessCodex ||
		dev.Metadata.Role != "Developer" || reviewer.Metadata.Role != "Reviewer" {
		t.Fatalf("team identity was not preserved: dev=%+v reviewer=%+v", dev, reviewer)
	}

	encoded, err := json.Marshal(dev)
	if err != nil {
		t.Fatal(err)
	}
	var exposed map[string]any
	if err := json.Unmarshal(encoded, &exposed); err != nil {
		t.Fatal(err)
	}
	if exposed["username"] != "alex" || exposed["agent_id"] != float64(dev.AgentID) {
		t.Fatalf("incorrect UI JSON contract: %s", encoded)
	}

	lease, err := service.BeginTurn(ctx, exemodels.BeginTurnInput{
		ParticipantID: dev.ID,
		AttemptID:     execution.AttemptID,
		Trigger:       models.TurnTriggerHuman,
		Prompt:        "test",
		Binary:        agent.Binary{Kind: agent.Codex, Path: "/bin/true"},
	})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := service.Authenticate(ctx, lease.Token)
	if err != nil {
		t.Fatal(err)
	}
	if principal.AgentID != dev.AgentID || principal.AgentName != dev.Metadata.AgentName ||
		principal.Harness != models.HarnessCodex || principal.Username != "alex" {
		t.Fatalf("MCP identity lost: %+v", principal)
	}
	view, err := service.Objective(ctx, principal)
	if err != nil {
		t.Fatal(err)
	}
	if view.You.AgentID != dev.AgentID || view.You.Name != dev.Metadata.AgentName || len(view.Participants) != 2 {
		t.Fatalf("objective identity lost: %+v", view)
	}
	if err := service.FinishTurn(ctx, lease.TurnID, exemodels.TurnOutcome{HarnessNotStarted: true}); err != nil {
		t.Fatal(err)
	}
}

func TestTeamAgentAssignmentsRejectDuplicateDuty(t *testing.T) {
	ctx := context.Background()
	fixture := coretest.New(t)
	execution := coretest.SeedExecution(t, fixture.Store,
		coretest.Member{Username: "one", Role: "Developer", Harness: models.HarnessClaude, Duty: models.DutyAssignee, Workdir: t.TempDir()},
	)
	agentID := coretest.SeedAgent(t, fixture.Store, "two", "Reviewer", models.HarnessCodex)
	err := fixture.Store.SaveParticipants(ctx, []models.ExecutionParticipant{{
		ExecutionID: execution.ID,
		AgentID:     agentID,
		Username:    "two",
		Harness:     models.HarnessCodex,
		Duty:        models.DutyAssignee,
		Workdir:     t.TempDir(),
		Metadata:    models.ParticipantMetadata{AgentName: "Two", Role: "Reviewer", ContextText: "bootstrap"},
	}})
	if err == nil {
		t.Fatal("a duplicate execution duty must be refused")
	}
}
