package sqlite

import (
	"context"
	"errors"
	"strconv"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func keyed(message models.Message, key, checksum string) models.Message {
	message.Key, message.Checksum = &key, &checksum
	return message
}

func TestSaveMessageReplaysByKeyAndRefusesAChangedChecksum(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	started := startExecution(t, db, seedProject(t, db, "ONE"), false)
	conversation := issueConversation(t, db, started.Issue)
	message := keyed(say(conversation, "dev", "hello"), "k1", "sum")
	message.ExecutionID = &started.Execution.ID

	first, created, err := db.SaveMessage(ctx, message)
	if err != nil || !created || first.ID == 0 || first.CreatedAt.IsZero() || !first.UpdatedAt.Equal(first.CreatedAt) {
		t.Fatalf("first = %+v, created %v, %v", first, created, err)
	}
	again, created, err := db.SaveMessage(ctx, message)
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("replay = %+v, created %v, %v", again, created, err)
	}
	if _, _, err := db.SaveMessage(ctx, keyed(say(conversation, "dev", "hello"), "k1", "other")); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a changed checksum = %v", err)
	}
	other, created, err := db.SaveMessage(ctx, keyed(say(conversation, "rev", "hello"), "k1", "sum"))
	if err != nil || !created || other.ID == first.ID {
		t.Fatalf("the same key from another sender must be a new message: %+v, %v, %v", other, created, err)
	}
	if _, _, err := db.SaveMessage(ctx, say(conversation, "dev", "unkeyed")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.SaveMessage(ctx, say(conversation, "dev", "unkeyed")); err != nil {
		t.Fatalf("messages without a key never replay: %v", err)
	}
}

func TestMailboxHandoffAndReviewsAreScopedToTheExecution(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	started := startExecution(t, db, seedProject(t, db, "ONE"), false)
	conversation := issueConversation(t, db, started.Issue)
	execution := started.Execution.ID
	send := func(sender, recipient, content string) models.Message {
		t.Helper()
		message := say(conversation, sender, content)
		message.ExecutionID, message.Recipient = &execution, recipient
		saved, _, err := db.SaveMessage(ctx, message)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	toRev := send("dev", "rev", "for rev")
	broadcast := send("dev", "", "for everyone")
	send("rev", "dev", "for dev")
	send("dev", "dev", "to myself is not inbox mail")

	inbox, err := db.Inbox(ctx, execution, "rev", 0, 10)
	if err != nil || len(inbox) != 2 || inbox[0].ID != toRev.ID || inbox[1].ID != broadcast.ID {
		t.Fatalf("rev inbox = %+v, %v", inbox, err)
	}
	if after, err := db.Inbox(ctx, execution, "rev", toRev.ID, 10); err != nil || len(after) != 1 || after[0].ID != broadcast.ID {
		t.Fatalf("after the cursor = %+v, %v", after, err)
	}
	if all, err := db.Messages(ctx, execution, 0, 2); err != nil || len(all) != 2 {
		t.Fatalf("limited messages = %+v, %v", all, err)
	}
	if has, err := db.HasHandoff(ctx, execution); err != nil || has {
		t.Fatalf("handoff before = %v, %v", has, err)
	}

	handoff := keyed(say(conversation, "dev", "ready"), "handoff-1", "h")
	handoff.Type, handoff.ExecutionID = models.MessageTypeHandoff, &execution
	if _, _, err := db.SaveMessage(ctx, handoff); err != nil {
		t.Fatal(err)
	}
	if has, err := db.HasHandoff(ctx, execution); err != nil || !has {
		t.Fatalf("handoff after = %v, %v", has, err)
	}

	attempt := started.Attempt.ID
	for i, verdict := range []models.ReviewVerdict{models.ReviewVerdictChangesRequested, models.ReviewVerdictApproved} {
		review := keyed(say(conversation, "rev", "Review verdict"), "review-"+string(rune('a'+i)), "r")
		review.Type, review.Verdict, review.ExecutionID, review.AttemptID = models.MessageTypeReview, verdict, &execution, &attempt
		review.Metadata.Review = &models.MessageReview{Summary: "findings", Verification: "[]"}
		if _, _, err := db.SaveMessage(ctx, review); err != nil {
			t.Fatal(err)
		}
	}
	reviews, err := db.Reviews(ctx, execution)
	if err != nil || len(reviews) != 2 || reviews[0].Verdict != models.ReviewVerdictChangesRequested || reviews[0].Metadata.Review.Summary != "findings" {
		t.Fatalf("reviews = %+v, %v", reviews, err)
	}
	if verdict, err := db.LatestVerdict(ctx, execution); err != nil || verdict != models.ReviewVerdictApproved {
		t.Fatalf("latest verdict = %q, %v", verdict, err)
	}
	if stored, err := db.Review(ctx, "review-a"); err != nil || stored.Verdict != models.ReviewVerdictChangesRequested {
		t.Fatalf("review by key = %+v, %v", stored, err)
	}
	if _, err := db.Review(ctx, "review-z"); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("a missing review = %v", err)
	}
	if _, err := db.LatestVerdict(ctx, 999); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("an execution without reviews = %v", err)
	}
}

func TestChatMessagesAreBoundedAndTheirUsageIsStoredOncePerReply(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	conversation, err := db.EnsureConversation(ctx, models.Conversation{Type: models.ConversationTypeHarness, RefID: "CLAUDE"})
	if err != nil {
		t.Fatal(err)
	}
	cost := int64(2500)
	input := int64(40)
	reply := models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeAgent, Sender: "Claude", Content: "hello",
		Metadata: models.MessageMetadata{Blocks: []models.MessageBlock{{Kind: models.MessageBlockKindText, ID: "b1", Text: "hello"}}, Error: "late"}}
	entries := []api.ChatEntry{
		{Message: models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeHuman, Sender: "human", Content: "hi"}},
		{Message: reply, Usage: &models.Usage{Harness: models.HarnessClaude, Model: "sonnet", UncachedInput: &input, CostMicroUSD: &cost,
			CostKind: models.UsageCostKindReported, Coverage: models.UsageCoverageComplete, NormalizationVersion: 1}},
		{Message: models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeAgent, Sender: "Claude", Content: "cost only"},
			Usage: &models.Usage{Harness: models.HarnessClaude, CostMicroUSD: &cost,
				CostKind: models.UsageCostKindReported, Coverage: models.UsageCoverageComplete, NormalizationVersion: 1}},
		{Message: models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeAgent, Sender: "Claude", Content: "no usage reported"}},
	}
	if err := db.AppendChatMessages(ctx, conversation.ID, entries); err != nil {
		t.Fatal(err)
	}
	messages, err := db.ChatMessages(ctx, conversation.ID, 2)
	if err != nil || len(messages) != 2 || messages[0].Content != "cost only" || messages[1].Content != "no usage reported" {
		t.Fatalf("messages = %+v, %v", messages, err)
	}
	if all, err := db.ChatMessages(ctx, conversation.ID, 4); err != nil || all[1].Metadata.Blocks[0].ID != "b1" || all[1].Metadata.Error != "late" {
		t.Fatalf("typed metadata = %+v, %v", all, err)
	}
	rows, unrecorded, err := db.ChatUsage(ctx)
	if err != nil || len(rows) != 1 || rows[0].Harness != models.HarnessClaude || rows[0].Replies != 2 || rows[0].TokenReplies != 1 ||
		rows[0].Input != 40 || rows[0].CostReplies != 2 || rows[0].CostMicroUSD != 5000 || unrecorded != 1 {
		t.Fatalf("chat usage = %+v, unrecorded %d, %v", rows, unrecorded, err)
	}
	refreshed, err := db.Conversation(ctx, models.ConversationTypeHarness, "CLAUDE", nil)
	if err != nil || !refreshed.UpdatedAt.After(conversation.UpdatedAt) {
		t.Fatalf("conversation = %+v, %v", refreshed, err)
	}
	if err := db.AppendChatMessages(ctx, 404, entries[:1]); err == nil {
		t.Fatal("appended to a conversation that does not exist")
	}
}

func TestChatTraceRowsListDirectConversationsWithTheirRecordedUsageOnly(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "ONE")
	other := seedProject(t, db, "TWO")
	agent := seedAgent(t, db, "dev")
	ref := strconv.FormatInt(agent.ID, 10)
	direct, err := db.CreateConversation(ctx, models.Conversation{Type: models.ConversationTypeAgent, RefID: ref, ProjectID: &project,
		Metadata: models.ConversationMetadata{Title: "Fix the README"}})
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := db.CreateConversation(ctx, models.Conversation{Type: models.ConversationTypeAgent, RefID: ref, ProjectID: &other})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateConversation(ctx, models.Conversation{Type: models.ConversationTypeAgent, RefID: ref, ProjectID: &project}); err != nil {
		t.Fatal(err)
	}
	human := func(text string) api.ChatEntry {
		return api.ChatEntry{Message: models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeHuman, Sender: "human", Content: text}}
	}
	reply := func(usage *models.Usage) api.ChatEntry {
		return api.ChatEntry{Message: models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeAgent, Sender: "dev", Content: "done"}, Usage: usage}
	}
	// The first reply records how it ran; the latest one does not, so the
	// harness comes from the latest reply that has it.
	ran := reply
	reply = func(usage *models.Usage) api.ChatEntry {
		entry := ran(usage)
		if usage != nil {
			entry.Message.Metadata.Run = &models.MessageRun{Harness: models.HarnessClaude}
		}
		return entry
	}
	input, cost := int64(40), int64(2500)
	for _, entries := range [][]api.ChatEntry{
		{human("one")},
		{reply(&models.Usage{Harness: models.HarnessClaude, UncachedInput: &input, CostMicroUSD: &cost, CostKind: models.UsageCostKindReported,
			Coverage: models.UsageCoverageComplete, NormalizationVersion: 1})},
		{human("two")},
		{reply(nil)},
	} {
		if err := db.AppendChatMessages(ctx, direct.ID, entries); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AppendChatMessages(ctx, elsewhere.ID, []api.ChatEntry{human("hi"), reply(nil)}); err != nil {
		t.Fatal(err)
	}

	rows, err := db.ChatTraceRows(ctx, &project, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	row := rows[0]
	if row.ConversationID != direct.ID || row.AgentID != agent.ID || row.ProjectID == nil || *row.ProjectID != project ||
		row.Metadata.Title != "Fix the README" || row.Prompts != 2 || row.Replies != 2 || row.Recorded != 1 ||
		row.Input == nil || *row.Input != 40 || row.Output != nil || row.CostReplies != 1 || *row.CostMicroUSD != 2500 ||
		row.Agent != "dev" || row.Harness != string(models.HarnessClaude) {
		t.Fatalf("row = %+v", row)
	}
	if row.StartedAt.IsZero() || row.EndedAt.Before(row.StartedAt) {
		t.Fatalf("times = %v .. %v", row.StartedAt, row.EndedAt)
	}
	all, err := db.ChatTraceRows(ctx, nil, 10)
	if err != nil || len(all) != 2 {
		t.Fatalf("every project = %+v, %v", all, err)
	}
	for _, row := range all {
		if row.ConversationID == elsewhere.ID && (row.Agent != "dev" || row.Harness != "") {
			t.Fatalf("a conversation whose replies recorded no run = %+v", row)
		}
	}
	usage, err := db.ConversationUsage(ctx, direct.ID)
	if err != nil || len(usage) != 1 || *usage[0].UncachedInput != 40 {
		t.Fatalf("usage = %+v, %v", usage, err)
	}
}
