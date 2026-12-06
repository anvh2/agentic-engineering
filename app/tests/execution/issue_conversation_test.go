package execution_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// conversation reads the whole durable conversation of the fixture issue.
func conversation(t *testing.T, f *execfixture.Fixture) []store.ConversationMessage {
	t.Helper()
	page, err := f.DB.ConversationMessages(context.Background(), store.ConversationQuery{IssueUID: f.IssueID, Limit: 500})
	if err != nil || page.HasMore {
		t.Fatalf("conversation: %v more=%v", err, page.HasMore)
	}
	return page.Messages
}

// fromDirector returns the Director messages that carry the request ID.
func fromDirector(messages []store.ConversationMessage, requestID string) []store.ConversationMessage {
	var found []store.ConversationMessage
	for _, m := range messages {
		if m.RequestID == requestID {
			found = append(found, m)
		}
	}
	return found
}

func TestConversationAttributesMessagesToAttemptsAndSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})

	// Attempt 1 fails after the objective exists; the Director writes to it.
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, issues.PhaseFailed)
	first := uuid.NewString()
	if result, err := f.Service.Comment(ctx, f.IssueID, first, "@dev first note"); err != nil || result.Delivery != "on_retry" {
		t.Fatalf("comment on a failed attempt: %+v %v", result, err)
	}

	// Attempt 2 resumes the same conversation and reaches review.
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	if view.Attempt != 2 {
		t.Fatalf("attempt = %d", view.Attempt)
	}
	second := uuid.NewString()
	f.AssigneeAdapter().Queue(f.Reply("It only changes the greeting."))
	if _, err := f.Service.SendConversationMessage(ctx, f.IssueID, second, "second note", 2, []string{view.Assignee.ID}); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, issues.PhaseInReview)

	check := func(label string) []store.ConversationMessage {
		t.Helper()
		messages := conversation(t, f)
		if got := fromDirector(messages, first); len(got) != 1 || got[0].Attempt != 1 || got[0].From != core.UsernameHuman || got[0].Body != "@dev first note" {
			t.Fatalf("%s: first note = %+v", label, got)
		}
		if got := fromDirector(messages, second); len(got) != 1 || got[0].Attempt != 2 {
			t.Fatalf("%s: second note = %+v", label, got)
		}
		replies := 0
		for _, m := range messages {
			if m.From == core.UsernameHuman {
				continue
			}
			// Agent messages take their attempt from the run that wrote them,
			// and keep the participant's identity.
			if m.Attempt < 1 || m.FromName == "" || m.FromHarness == "" || m.FromDuty == "" {
				t.Fatalf("%s: unattributed agent message %+v", label, m)
			}
			if m.Body == "It only changes the greeting." {
				replies++
				if m.Attempt != 2 || m.FromName != view.Assignee.Name {
					t.Fatalf("%s: reply = %+v", label, m)
				}
			}
		}
		if replies != 1 {
			t.Fatalf("%s: %d replies", label, replies)
		}
		for i := 1; i < len(messages); i++ {
			if messages[i-1].Seq >= messages[i].Seq {
				t.Fatalf("%s: messages are not in sequence order", label)
			}
		}
		return messages
	}
	before := check("before restart")

	// A repeated request creates no second message and no second attribution.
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
	attempts, err := f.DB.ConversationAttempts(ctx, f.IssueID)
	if err != nil || len(attempts) < 2 || attempts[0].Attempt != 1 || attempts[len(attempts)-1].Attempt != 2 {
		t.Fatalf("attempt summary: %+v %v", attempts, err)
	}
}

func TestFreshStartKeepsOneConversationWithoutDuplicates(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	failed := f.Wait(t, issues.PhaseFailed)
	note := uuid.NewString()
	if _, err := f.Service.Comment(ctx, f.IssueID, note, "@dev keep the greeting"); err != nil {
		t.Fatal(err)
	}

	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.StartIssue(t, f.IssueID, true)
	view := f.Wait(t, issues.PhaseInReview)
	if view.ObjectiveID == failed.ObjectiveID || view.Attempt != 2 {
		t.Fatalf("fresh start: objective %q attempt %d", view.ObjectiveID, view.Attempt)
	}

	// The new native sessions still receive the Director's note.
	specs := f.AssigneeAdapter().Specs()
	if last := specs[len(specs)-1]; !strings.Contains(last.Prompt, "keep the greeting") {
		t.Fatalf("the fresh session did not receive the Director's note:\n%s", last.Prompt)
	}
	// The conversation holds it once, in the attempt that wrote it.
	messages := conversation(t, f)
	if got := fromDirector(messages, note); len(got) != 1 || got[0].Attempt != 1 {
		t.Fatalf("director note = %+v", got)
	}
	humans := 0
	for _, m := range messages {
		if m.From == core.UsernameHuman {
			humans++
		}
	}
	if humans != 1 {
		t.Fatalf("%d Director messages after a fresh start, want 1", humans)
	}

	// Both objectives belong to one conversation that survives a restart.
	f.Restart(t)
	if again := conversation(t, f); len(again) != len(messages) {
		t.Fatalf("restart changed the conversation: %d -> %d", len(messages), len(again))
	}
}
