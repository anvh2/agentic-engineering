package execution_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/google/uuid"
)

func conversation(t *testing.T, f *execfixture.Fixture) []collaborationapi.Message {
	t.Helper()
	page, err := f.Conversations.Conversation(context.Background(), f.Project, collaborationapi.ConversationQuery{IssueID: f.IssueID, Limit: collaborationapi.MaxReadLimit})
	if err != nil || page.HasMore {
		t.Fatalf("conversation: %v more=%v", err, page.HasMore)
	}
	return page.Messages
}

func fromDirector(messages []collaborationapi.Message, requestID string) []collaborationapi.Message {
	var found []collaborationapi.Message
	for _, m := range messages {
		if m.Key != nil && *m.Key == requestID {
			found = append(found, m)
		}
	}
	return found
}

func TestConversationAttributesMessagesToAttemptsAndSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})

	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	first := uuid.NewString()
	if result, err := f.Service.Comment(ctx, f.IssueID, first, "@dev first note"); err != nil || result.Disposition != "on_retry" {
		t.Fatalf("comment on a failed attempt: %+v %v", result, err)
	}

	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if view.Attempt != 2 {
		t.Fatalf("attempt = %d", view.Attempt)
	}
	second := uuid.NewString()
	f.AssigneeAdapter().Queue(f.Reply("It only changes the greeting."))
	if _, err := f.Service.SendConversationMessage(ctx, f.IssueID, second, "second note", 2, []int64{view.Assignee.ID}); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, models.ExecutionPhaseInReview)

	check := func(label string) []collaborationapi.Message {
		t.Helper()
		messages := conversation(t, f)
		if got := fromDirector(messages, first); len(got) != 1 || got[0].AttemptNumber != 1 || got[0].Sender != models.UsernameHuman || got[0].Content != "@dev first note" {
			t.Fatalf("%s: first note = %+v", label, got)
		}
		if got := fromDirector(messages, second); len(got) != 1 || got[0].AttemptNumber != 2 {
			t.Fatalf("%s: second note = %+v", label, got)
		}
		replies := 0
		for _, m := range messages {
			if m.Sender == models.UsernameHuman || m.Sender == models.UsernameSystem {
				continue
			}
			if m.AttemptNumber < 1 || m.SenderName == "" || m.SenderHarness == "" || m.SenderDuty == "" {
				t.Fatalf("%s: unattributed agent message %+v", label, m)
			}
			if m.Content == "It only changes the greeting." {
				replies++
				if m.AttemptNumber != 2 || m.SenderName != view.Assignee.Name {
					t.Fatalf("%s: reply = %+v", label, m)
				}
			}
		}
		if replies != 1 {
			t.Fatalf("%s: %d replies", label, replies)
		}
		for i := 1; i < len(messages); i++ {
			if messages[i-1].ID >= messages[i].ID {
				t.Fatalf("%s: messages are not in sequence order", label)
			}
		}
		return messages
	}
	before := check("before restart")

	if _, err := f.Service.Comment(ctx, f.IssueID, first, "@dev first note"); err != nil {
		t.Fatal(err)
	}
	if after := conversation(t, f); len(after) != len(before) {
		t.Fatalf("a repeated request added messages: %d -> %d", len(before), len(after))
	}

	f.Restart(t)
	restored := check("after restart")
	if len(restored) != len(before) {
		t.Fatalf("restart changed the conversation: %d -> %d", len(before), len(restored))
	}
	attempts, err := f.DB.IssueAttempts(ctx, f.IssueID)
	if err != nil || len(attempts) < 2 || attempts[0].Number != 1 || attempts[len(attempts)-1].Number != 2 {
		t.Fatalf("attempt summary: %+v %v", attempts, err)
	}
}

func TestConversationQueryIsBoundedPagedAndProjectScoped(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	for i := range 5 {
		if _, err := f.Service.Comment(ctx, f.IssueID, uuid.NewString(), "note "+strings.Repeat("x", i)); err != nil {
			t.Fatal(err)
		}
	}
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	if _, err := f.Service.Comment(ctx, f.IssueID, uuid.NewString(), "note in attempt two"); err != nil {
		t.Fatal(err)
	}

	page, err := f.Conversations.Conversation(ctx, f.Project, collaborationapi.ConversationQuery{IssueID: f.IssueID, AttemptNumber: 0, BeforeID: 0, Limit: 2})
	if err != nil || len(page.Messages) != 2 || !page.HasMore || page.Messages[1].Content != "note in attempt two" {
		t.Fatalf("newest page: %+v %v", page, err)
	}
	collected := slices.Clone(page.Messages)
	for page.HasMore {
		if page, err = f.Conversations.Conversation(ctx, f.Project, collaborationapi.ConversationQuery{IssueID: f.IssueID, AttemptNumber: 0, BeforeID: page.Messages[0].ID, Limit: 2}); err != nil || len(page.Messages) > 2 {
			t.Fatalf("older page: %+v %v", page, err)
		}
		collected = append(slices.Clone(page.Messages), collected...)
	}
	if all := conversation(t, f); len(collected) != len(all) {
		t.Fatalf("paged %d messages, the whole conversation has %d", len(collected), len(all))
	}
	for i := 1; i < len(collected); i++ {
		if collected[i-1].ID >= collected[i].ID {
			t.Fatal("pages overlap or are out of order")
		}
	}
	only, err := f.Conversations.Conversation(ctx, f.Project, collaborationapi.ConversationQuery{IssueID: f.IssueID, AttemptNumber: 1, BeforeID: 0, Limit: 100})
	if err != nil || len(only.Messages) != 6 || only.HasMore || only.AttemptNumber != 1 {
		t.Fatalf("attempt 1: %+v %v", only, err)
	}
	counts := map[int]int{}
	for _, a := range only.Attempts {
		counts[a.Number] = a.Messages
	}
	if counts[1] != 6 || counts[2] != 2 {
		t.Fatalf("attempt counts = %+v", only.Attempts)
	}

	if _, err := f.Conversations.Conversation(ctx, f.Project+1, collaborationapi.ConversationQuery{IssueID: f.IssueID, AttemptNumber: 0, BeforeID: 0, Limit: 10}); !errors.Is(err, erp.IssueNotFound) {
		t.Fatalf("another project's read: %v", err)
	}
	if _, err := f.Conversations.Conversation(ctx, f.Project, collaborationapi.ConversationQuery{IssueID: f.IssueID, AttemptNumber: -1, BeforeID: 0, Limit: 10}); !errors.Is(err, erp.IssueInvalid) {
		t.Fatalf("negative attempt: %v", err)
	}
	if _, err := f.Conversations.Conversation(ctx, f.Project, collaborationapi.ConversationQuery{IssueID: 999999, AttemptNumber: 0, BeforeID: 0, Limit: 10}); err == nil {
		t.Fatal("an unknown issue has a conversation")
	}
	idle := f.AddIssue(t, f.Project, "IDLE")
	if empty, err := f.Conversations.Conversation(ctx, f.Project, collaborationapi.ConversationQuery{IssueID: idle, AttemptNumber: 0, BeforeID: 0, Limit: 10}); err != nil || len(empty.Messages) != 0 || len(empty.Attempts) != 0 {
		t.Fatalf("issue without execution: %+v %v", empty, err)
	}
}

func TestFreshStartKeepsOneConversationWithoutDuplicates(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	failed := f.Wait(t, models.ExecutionPhaseFailed)
	note := uuid.NewString()
	if _, err := f.Service.Comment(ctx, f.IssueID, note, "@dev keep the greeting"); err != nil {
		t.Fatal(err)
	}

	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.StartIssue(t, f.IssueID, true)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if view.ID == failed.ID || view.Attempt != 2 {
		t.Fatalf("fresh start: objective %d attempt %d", view.ID, view.Attempt)
	}

	specs := f.AssigneeAdapter().Specs()
	if last := specs[len(specs)-1]; !strings.Contains(last.Prompt, "keep the greeting") {
		t.Fatalf("the fresh session did not receive the Director's note:\n%s", last.Prompt)
	}
	if last := specs[len(specs)-1]; !strings.Contains(last.Prompt, "[Carried over:") ||
		strings.Index(last.Prompt, "[Carried over:") > strings.Index(last.Prompt, "keep the greeting") {
		t.Fatalf("the fresh session received the earlier note without its provenance:\n%s", last.Prompt)
	}
	messages := conversation(t, f)
	if got := fromDirector(messages, note); len(got) != 1 || got[0].AttemptNumber != 1 {
		t.Fatalf("director note = %+v", got)
	}
	humans := 0
	for _, m := range messages {
		if m.Sender == models.UsernameHuman {
			humans++
		}
	}
	if humans != 1 {
		t.Fatalf("%d Director messages after a fresh start, want 1", humans)
	}

	f.Restart(t)
	if again := conversation(t, f); len(again) != len(messages) {
		t.Fatalf("restart changed the conversation: %d -> %d", len(messages), len(again))
	}
}
