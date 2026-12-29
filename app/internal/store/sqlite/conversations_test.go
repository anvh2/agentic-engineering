package sqlite

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func issueConversation(t *testing.T, db *Store, issue int64) int64 {
	t.Helper()
	conversation, err := db.EnsureConversation(context.Background(), models.Conversation{Type: models.ConversationTypeIssue, RefID: strconv.FormatInt(issue, 10)})
	if err != nil {
		t.Fatal(err)
	}
	return conversation.ID
}

func say(conversation int64, sender, content string) models.Message {
	return models.Message{ConversationID: conversation, Type: models.MessageTypeText, SenderType: models.SenderTypeAgent, Sender: sender, Content: content}
}

func TestEnsureConversationIsOnePerScopeAndRefusesMissingTargets(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "ONE")
	agent := seedAgent(t, db, "dev")
	issue, err := db.CreateIssue(ctx, newIssue(project, "work"))
	if err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(agent.ID, 10)
	for _, scope := range []models.Conversation{
		{Type: models.ConversationTypeIssue, RefID: strconv.FormatInt(issue, 10)},
		{Type: models.ConversationTypeAgent, RefID: id},
		{Type: models.ConversationTypeAgent, RefID: id, ProjectID: &project},
		{Type: models.ConversationTypeHarness, RefID: "CODEX"},
	} {
		first, err := db.EnsureConversation(ctx, scope)
		if err != nil {
			t.Fatalf("ensure %+v: %v", scope, err)
		}
		again, err := db.EnsureConversation(ctx, scope)
		if err != nil || again.ID != first.ID {
			t.Fatalf("a second ensure created %d, want %d (%v)", again.ID, first.ID, err)
		}
	}
	var rows int
	if err := db.db.QueryRowContext(ctx, `SELECT count(*) FROM conversations`).Scan(&rows); err != nil || rows != 4 {
		t.Fatalf("conversations = %d, %v", rows, err)
	}
	ghost := int64(404)
	for name, scope := range map[string]models.Conversation{
		"missing issue":   {Type: models.ConversationTypeIssue, RefID: "404"},
		"missing agent":   {Type: models.ConversationTypeAgent, RefID: "404"},
		"missing project": {Type: models.ConversationTypeAgent, RefID: id, ProjectID: &ghost},
		"bad reference":   {Type: models.ConversationTypeIssue, RefID: "key"},
	} {
		if _, err := db.EnsureConversation(ctx, scope); !errors.Is(err, store.ErrMissing) {
			t.Errorf("%s = %v, want missing", name, err)
		}
	}
	found, err := db.Conversation(ctx, models.ConversationTypeAgent, id, &project)
	if err != nil || found.ProjectID == nil || *found.ProjectID != project {
		t.Fatalf("conversation = %+v, %v", found, err)
	}
	if _, err := db.Conversation(ctx, models.ConversationTypeHarness, "CLAUDE", nil); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("an unknown harness conversation = %v", err)
	}
}

func TestConversationMetadataKeepsTheLatestSession(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	conversation, err := db.EnsureConversation(ctx, models.Conversation{Type: models.ConversationTypeHarness, RefID: "CLAUDE"})
	if err != nil {
		t.Fatal(err)
	}
	metadata := models.ConversationMetadata{RepositoryDir: "/repo", LatestSession: &models.LatestSession{SessionID: "s1", Scope: "project", ContextSize: 200000, ContextUsed: 1200}}
	if err := db.SaveConversationMetadata(ctx, conversation.ID, metadata); err != nil {
		t.Fatal(err)
	}
	stored, err := db.Conversation(ctx, models.ConversationTypeHarness, "CLAUDE", nil)
	if err != nil || stored.Metadata.RepositoryDir != "/repo" || stored.Metadata.LatestSession.ContextUsed != 1200 || !stored.UpdatedAt.After(stored.CreatedAt) {
		t.Fatalf("stored = %+v, %v", stored, err)
	}
	if err := db.SaveConversationMetadata(ctx, 404, metadata); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a missing conversation = %v", err)
	}
}

func TestIssueMessagesPageByAttemptAreAttributedAndKeepTheirDeliveryState(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	started := startExecution(t, db, seedProject(t, db, "ONE"), false)
	developer := seedAgent(t, db, "dev")
	if err := db.SaveParticipants(ctx, []models.ExecutionParticipant{participantOf(started, developer, models.DutyAssignee)}); err != nil {
		t.Fatal(err)
	}
	conversation := issueConversation(t, db, started.Issue)
	attempt := started.Attempt.ID
	for i, text := range []string{"one", "two", "three"} {
		message := say(conversation, "dev", text)
		message.ExecutionID, message.AttemptID = &started.Execution.ID, &attempt
		if i == 0 {
			message.Sender, message.SenderType = "human", models.SenderTypeHuman
		}
		if _, _, err := db.SaveMessage(ctx, message); err != nil {
			t.Fatal(err)
		}
	}
	unattributed := say(conversation, "human", "before any attempt")
	unattributed.SenderType = models.SenderTypeHuman
	if _, _, err := db.SaveMessage(ctx, unattributed); err != nil {
		t.Fatal(err)
	}

	page, more, err := db.IssueMessages(ctx, api.ConversationQuery{IssueID: started.Issue, Limit: 2})
	if err != nil || !more || len(page) != 2 || page[0].Content != "three" || page[1].Content != "before any attempt" {
		t.Fatalf("newest page = %+v, more %v, %v", page, more, err)
	}
	older, more, err := db.IssueMessages(ctx, api.ConversationQuery{IssueID: started.Issue, BeforeID: page[0].ID, Limit: 5})
	if err != nil || more || len(older) != 2 {
		t.Fatalf("older page = %+v, more %v, %v", older, more, err)
	}
	if older[1].SenderName != "dev" || older[1].SenderHarness != "CODEX" || older[1].SenderDuty != "ASSIGNEE" || older[1].AttemptNumber != 1 {
		t.Fatalf("attribution = %+v", older[1])
	}
	byAttempt, _, err := db.IssueMessages(ctx, api.ConversationQuery{IssueID: started.Issue, AttemptNumber: 1, Limit: 10})
	if err != nil || len(byAttempt) != 3 {
		t.Fatalf("attempt 1 = %+v, %v", byAttempt, err)
	}
	attempts, err := db.IssueAttempts(ctx, started.Issue)
	if err != nil || len(attempts) != 2 || attempts[0].Number != 0 || attempts[0].Messages != 1 || attempts[1].Number != 1 || attempts[1].Messages != 3 {
		t.Fatalf("attempts = %+v, %v", attempts, err)
	}

	before := page[0].UpdatedAt
	time.Sleep(2 * time.Millisecond)
	deliveries := []models.MessageDelivery{{Recipient: "rev", Status: models.MessageDeliveryQueued}, {Recipient: "dev", Status: models.MessageDeliveryDelivered}}
	if err := db.SetMessageDeliveries(ctx, page[0].ID, deliveries); err != nil {
		t.Fatal(err)
	}
	if err := db.SetMessageDeliveries(ctx, page[0].ID, []models.MessageDelivery{{Recipient: "rev", Status: models.MessageDeliveryFailed, Error: "no session"}}); err != nil {
		t.Fatal(err)
	}
	refreshed, _, err := db.IssueMessages(ctx, api.ConversationQuery{IssueID: started.Issue, Limit: 2})
	if err != nil || len(refreshed) != 2 {
		t.Fatal(err)
	}
	got := refreshed[0].Metadata.Deliveries
	if len(got) != 2 || got[0].Status != models.MessageDeliveryFailed || got[0].Error != "no session" || got[1].Status != models.MessageDeliveryDelivered {
		t.Fatalf("deliveries = %+v", got)
	}
	if !refreshed[0].UpdatedAt.After(before) {
		t.Fatalf("UpdatedAt = %v, was %v: a delivery change must bump it", refreshed[0].UpdatedAt, before)
	}
	if err := db.SetMessageDeliveries(ctx, page[0].ID, []models.MessageDelivery{{Recipient: "x", Status: "LOST"}}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("an unknown delivery status = %v", err)
	}
	if err := db.SetMessageDeliveries(ctx, 404, deliveries); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("a missing message = %v", err)
	}
}

func TestDeleteAgentConversationRefusesIssueAndHarness(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "ONE")
	agent := seedAgent(t, db, "dev")
	issue, err := db.CreateIssue(ctx, newIssue(project, "work"))
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range []models.Conversation{
		{Type: models.ConversationTypeIssue, RefID: strconv.FormatInt(issue, 10)},
		{Type: models.ConversationTypeHarness, RefID: "CODEX"},
	} {
		conversation, err := db.EnsureConversation(ctx, scope)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteAgentConversation(ctx, conversation.ID); !errors.Is(err, store.ErrMissing) {
			t.Fatalf("protected conversation deleted: %v", err)
		}
	}
	direct, err := db.CreateConversation(ctx, models.Conversation{Type: models.ConversationTypeAgent, RefID: strconv.FormatInt(agent.ID, 10)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteAgentConversation(ctx, direct.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ConversationByID(ctx, direct.ID); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("deleted conversation still exists: %v", err)
	}
}
