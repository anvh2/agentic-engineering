package execution_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/google/uuid"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// conversation reads the whole durable conversation of the fixture issue.
func conversation(t *testing.T, f *execfixture.Fixture) []collaborationapi.ConversationMessage {
	t.Helper()
	messages, more, err := f.DB.ConversationMessages(context.Background(), collaborationapi.ConversationQuery{IssueUID: f.IssueID, Limit: 500})
	if err != nil || more {
		t.Fatalf("conversation: %v more=%v", err, more)
	}
	return messages
}

// fromDirector returns the Director messages that carry the request ID.
func fromDirector(messages []collaborationapi.ConversationMessage, requestID string) []collaborationapi.ConversationMessage {
	var found []collaborationapi.ConversationMessage
	for _, m := range messages {
		if m.RequestID == requestID {
			found = append(found, m)
		}
	}
	return found
}

func TestConversationAttributesMessagesToAttemptsAndSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})

	// Attempt 1 fails after the objective exists; the Director writes to it.
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, workflowapi.PhaseFailed)
	first := uuid.NewString()
	if result, err := f.Service.Comment(ctx, f.IssueID, first, "@dev first note"); err != nil || result.Delivery != "on_retry" {
		t.Fatalf("comment on a failed attempt: %+v %v", result, err)
	}

	// Attempt 2 resumes the same conversation and reaches review.
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	if view.Attempt != 2 {
		t.Fatalf("attempt = %d", view.Attempt)
	}
	second := uuid.NewString()
	f.AssigneeAdapter().Queue(f.Reply("It only changes the greeting."))
	if _, err := f.Service.SendConversationMessage(ctx, f.IssueID, second, "second note", 2, []string{view.Assignee.ID}); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseInReview)

	check := func(label string) []collaborationapi.ConversationMessage {
		t.Helper()
		messages := conversation(t, f)
		if got := fromDirector(messages, first); len(got) != 1 || got[0].Attempt != 1 || got[0].From != runtimemodel.UsernameHuman || got[0].Body != "@dev first note" {
			t.Fatalf("%s: first note = %+v", label, got)
		}
		if got := fromDirector(messages, second); len(got) != 1 || got[0].Attempt != 2 {
			t.Fatalf("%s: second note = %+v", label, got)
		}
		replies := 0
		for _, m := range messages {
			if m.From == runtimemodel.UsernameHuman {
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

func TestConversationQueryIsBoundedPagedAndProjectScoped(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, workflowapi.PhaseFailed)
	for i := range 5 {
		if _, err := f.Service.Comment(ctx, f.IssueID, uuid.NewString(), "note "+strings.Repeat("x", i)); err != nil {
			t.Fatal(err)
		}
	}
	// Attempt 2 fails too, and the Director writes once more.
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, workflowapi.PhaseFailed)
	if _, err := f.Service.Comment(ctx, f.IssueID, uuid.NewString(), "note in attempt two"); err != nil {
		t.Fatal(err)
	}

	// The newest page is bounded, and older pages continue without overlap.
	page, err := f.Conversations.Page(ctx, f.Project, f.IssueID, 0, 0, 2)
	if err != nil || len(page.Messages) != 2 || !page.HasMore || page.Messages[1].Body != "note in attempt two" {
		t.Fatalf("newest page: %+v %v", page, err)
	}
	collected := slices.Clone(page.Messages)
	for page.HasMore {
		if page, err = f.Conversations.Page(ctx, f.Project, f.IssueID, 0, page.Messages[0].Seq, 2); err != nil || len(page.Messages) > 2 {
			t.Fatalf("older page: %+v %v", page, err)
		}
		collected = append(slices.Clone(page.Messages), collected...)
	}
	if len(collected) != 6 {
		t.Fatalf("paged %d messages, want 6", len(collected))
	}
	for i := 1; i < len(collected); i++ {
		if collected[i-1].Seq >= collected[i].Seq {
			t.Fatal("pages overlap or are out of order")
		}
	}
	// A page reports every attempt, whichever one it is limited to.
	only, err := f.Conversations.Page(ctx, f.Project, f.IssueID, 1, 0, 100)
	if err != nil || len(only.Messages) != 5 || only.HasMore || only.Attempt != 1 {
		t.Fatalf("attempt 1: %+v %v", only, err)
	}
	counts := map[int]int{}
	for _, a := range only.Attempts {
		counts[a.Attempt] = a.Messages
	}
	if counts[1] != 5 || counts[2] != 1 {
		t.Fatalf("attempt counts = %+v", only.Attempts)
	}

	// The conversation belongs to its project, and bad input is refused.
	if _, err := f.Conversations.Page(ctx, "another-project", f.IssueID, 0, 0, 10); !errors.Is(err, erp.IssueNotFound) {
		t.Fatalf("another project's read: %v", err)
	}
	if _, err := f.Conversations.Page(ctx, f.Project, f.IssueID, -1, 0, 10); !errors.Is(err, erp.IssueInvalid) {
		t.Fatalf("negative attempt: %v", err)
	}
	if _, err := f.Conversations.Page(ctx, f.Project, "missing-issue", 0, 0, 10); err == nil {
		t.Fatal("an unknown issue has a conversation")
	}
	// An issue that never ran has no conversation yet, not an error.
	idle := f.AddIssue(t, f.Project, "IDLE")
	if empty, err := f.Conversations.Page(ctx, f.Project, idle, 0, 0, 10); err != nil || len(empty.Messages) != 0 || len(empty.Attempts) != 0 {
		t.Fatalf("issue without execution: %+v %v", empty, err)
	}
}

func TestFreshStartKeepsOneConversationWithoutDuplicates(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	failed := f.Wait(t, workflowapi.PhaseFailed)
	note := uuid.NewString()
	if _, err := f.Service.Comment(ctx, f.IssueID, note, "@dev keep the greeting"); err != nil {
		t.Fatal(err)
	}

	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.StartIssue(t, f.IssueID, true)
	view := f.Wait(t, workflowapi.PhaseInReview)
	if view.ObjectiveID == failed.ObjectiveID || view.Attempt != 2 {
		t.Fatalf("fresh start: objective %q attempt %d", view.ObjectiveID, view.Attempt)
	}

	// The new native sessions still receive the Director's note.
	specs := f.AssigneeAdapter().Specs()
	if last := specs[len(specs)-1]; !strings.Contains(last.Prompt, "keep the greeting") {
		t.Fatalf("the fresh session did not receive the Director's note:\n%s", last.Prompt)
	}
	// It arrives as a carried-over comment, not as the task: a change request
	// about the abandoned attempt's report must not displace the fresh task.
	if last := specs[len(specs)-1]; !strings.Contains(last.Prompt, "[Carried over:") ||
		strings.Index(last.Prompt, "[Carried over:") > strings.Index(last.Prompt, "keep the greeting") {
		t.Fatalf("the fresh session received the earlier note without its provenance:\n%s", last.Prompt)
	}
	// The conversation holds it once, in the attempt that wrote it.
	messages := conversation(t, f)
	if got := fromDirector(messages, note); len(got) != 1 || got[0].Attempt != 1 {
		t.Fatalf("director note = %+v", got)
	}
	humans := 0
	for _, m := range messages {
		if m.From == runtimemodel.UsernameHuman {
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
