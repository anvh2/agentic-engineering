package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func participantOf(started startedExecution, agent models.Agent, duty models.Duty) models.ExecutionParticipant {
	return models.ExecutionParticipant{
		ExecutionID: started.Execution.ID,
		AgentID:     agent.ID,
		Username:    agent.Username,
		Harness:     agent.Harness,
		Duty:        duty,
		Workdir:     "/work/" + agent.Username,
		Metadata:    models.ParticipantMetadata{AgentName: agent.Name, Role: "Developer", Model: agent.Model},
	}
}

func TestSaveParticipantsFreezesTheContextAndKeepsTheMailboxCursorOnReplay(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	started := startExecution(t, db, seedProject(t, db, "ONE"), false)
	developer, reviewer := seedAgent(t, db, "dev"), seedAgent(t, db, "rev")

	first := participantOf(started, developer, models.DutyAssignee)
	first.Metadata.Context = models.ParticipantContext{KnowledgeVersion: "v1", LoadedDocuments: []string{"go"}, RoleBytes: 10, KnowledgeBytes: 20}
	first.Metadata.ContextText = "frozen context"
	if err := db.SaveParticipants(ctx, []models.ExecutionParticipant{first, participantOf(started, reviewer, models.DutyReviewer)}); err != nil {
		t.Fatal(err)
	}
	stored, err := db.Participants(ctx, started.Execution.ID)
	if err != nil || len(stored) != 2 || stored[0].Username != "dev" {
		t.Fatalf("participants = %+v, %v", stored, err)
	}
	if stored[0].Metadata.ContextText != "frozen context" || stored[0].Metadata.Context.KnowledgeVersion != "v1" || stored[0].Metadata.Context.LoadedDocuments[0] != "go" {
		t.Fatalf("the frozen context was not stored: %+v", stored[0].Metadata)
	}
	if err := db.AdvanceReadCursor(ctx, stored[0].ID, 7); err != nil {
		t.Fatal(err)
	}
	if err := db.AdvanceReadCursor(ctx, stored[0].ID, 3); err != nil {
		t.Fatal(err)
	}
	first.Workdir = "/moved"
	if err := db.SaveParticipants(ctx, []models.ExecutionParticipant{first}); err != nil {
		t.Fatal(err)
	}
	replayed, err := db.Participant(ctx, stored[0].ID)
	if err != nil || replayed.Workdir != "/moved" || replayed.ReadMessageID != 7 {
		t.Fatalf("replayed participant = %+v, %v", replayed, err)
	}
}

func TestSaveParticipantsRefusesAnUnknownAgentAndRollsBackTheBatch(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	started := startExecution(t, db, seedProject(t, db, "ONE"), false)
	developer := seedAgent(t, db, "dev")
	ghost := participantOf(started, models.Agent{ID: 99, Username: "ghost", Harness: models.HarnessCodex}, models.DutyReviewer)
	err := db.SaveParticipants(ctx, []models.ExecutionParticipant{participantOf(started, developer, models.DutyAssignee), ghost})
	if !errors.Is(err, store.ErrMissing) {
		t.Fatalf("an unknown agent = %v", err)
	}
	if stored, _ := db.Participants(ctx, started.Execution.ID); len(stored) != 0 {
		t.Fatalf("a refused batch left participants: %+v", stored)
	}
	if _, err := db.Participant(ctx, 404); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("a missing participant = %v", err)
	}
}
