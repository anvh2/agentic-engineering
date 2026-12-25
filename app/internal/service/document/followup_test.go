package document

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	api "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// planInConversation creates an approved plan from a Lead conversation with
// two linked issues, the second waiting for the first.
func planInConversation(t *testing.T, f *fixture) (api.Document, int64, int64, int64) {
	t.Helper()
	ctx := context.Background()
	project := f.project
	conversation, err := f.store.CreateConversation(ctx, models.Conversation{Type: models.ConversationTypeAgent, RefID: strconv.FormatInt(f.dev, 10), ProjectID: &project})
	if err != nil {
		t.Fatal(err)
	}
	created, err := f.service.Create(ctx, api.Create{ProjectID: f.project, Type: models.DocumentTypePlan, Title: "Retry", Content: "# Retry", Author: agentAuthor, ConversationID: conversation.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Approve(ctx, created.ID, 1); err != nil {
		t.Fatal(err)
	}
	first, second := f.issue("schema", true), f.issue("api", true)
	for _, link := range []api.IssueLink{{DocumentID: created.ID, IssueID: first}, {DocumentID: created.ID, IssueID: second, DependsOn: []int64{first}}} {
		if err := f.service.LinkIssue(ctx, link); err != nil {
			t.Fatal(err)
		}
	}
	f.awaitStart(first)
	return created, conversation.ID, first, second
}

func (f *fixture) view(issueID int64, e executionapi.Execution) {
	f.executions.mu.Lock()
	if f.executions.views == nil {
		f.executions.views = map[int64]executionapi.Execution{}
	}
	e.ID, e.IssueID = issueID*10, issueID
	f.executions.views[issueID] = e
	f.executions.mu.Unlock()
}

// awaitNotes waits until the plan has n notes its Lead was not given.
func awaitNotes(t *testing.T, s Service, id int64, n int) api.FollowUp {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := s.FollowUp(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Notes) == n {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("notes = %+v, want %d", got.Notes, n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAReviewedIssueWritesOneNoteAndAFollowUpIsDueOnlyWhenTheOwnerTurnedThemOn(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	plan, conversation, first, _ := planInConversation(t, f)
	approved := executionapi.Execution{Execution: models.Execution{Phase: models.ExecutionPhaseInReview, Metadata: models.ExecutionMetadata{Verdict: models.ReviewVerdictApproved, ReviewRounds: 2}}}
	f.view(first, approved)
	f.service.IssueChanged(first)
	f.service.IssueChanged(first)
	got := awaitNotes(t, f.service, plan.ID, 1)
	note := got.Notes[0]
	if note.Kind != "reviewed" || !strings.Contains(note.Text, "passed independent review (round 2)") || !strings.Contains(note.Text, "--after-review") {
		t.Fatalf("note = %+v", note)
	}
	if got.Due || got.State != models.FollowUpsOff || got.ConversationID != conversation || got.AgentID != f.dev {
		t.Fatalf("follow-ups off: %+v", got)
	}
	// A restart (a second service on the same store) writes nothing twice.
	again := f.open()
	again.IssueChanged(first)
	time.Sleep(200 * time.Millisecond)
	awaitNotes(t, again, plan.ID, 1)

	if _, err := f.service.SetFollowUps(ctx, plan.ID, models.FollowUpsOn); err != nil {
		t.Fatal(err)
	}
	due, err := f.service.DueFollowUps(ctx)
	if err != nil || len(due) != 1 || due[0].DocumentID != plan.ID || len(due[0].Notes) != 1 {
		t.Fatalf("due = %+v, %v", due, err)
	}
	if _, err := f.service.Orchestrate(ctx, plan.ID, models.OrchestrationPaused); err != nil {
		t.Fatal(err)
	}
	if due, _ := f.service.DueFollowUps(ctx); len(due) != 0 {
		t.Fatalf("a paused plan has follow-ups due: %+v", due)
	}
}

func TestCarriedNotesAreNotDueAgainAndTheDailyCapHoldsFollowUps(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	plan, conversation, first, second := planInConversation(t, f)
	if _, err := f.service.SetFollowUps(ctx, plan.ID, models.FollowUpsOn); err != nil {
		t.Fatal(err)
	}
	f.view(first, executionapi.Execution{Execution: models.Execution{Phase: models.ExecutionPhaseFailed}, Attempt: 2, AttemptsLeft: 1})
	f.service.IssueChanged(first)
	got := awaitNotes(t, f.service, plan.ID, 1)
	if got.Notes[0].Kind != "failed" || !strings.Contains(got.Notes[0].Text, "attempt 2, 1 left") {
		t.Fatalf("failed note = %+v", got.Notes[0])
	}
	carry := func(automatic bool, keys ...string) {
		entry := models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeHuman, Sender: models.UsernameHuman, Content: "follow up",
			Metadata: models.MessageMetadata{FollowUp: &models.MessageFollowUp{Plan: plan.Key, Automatic: automatic, Carries: keys}}}
		if err := f.store.AppendChatMessages(ctx, conversation, []collaborationapi.ChatEntry{{Message: entry}}); err != nil {
			t.Fatal(err)
		}
	}
	// A follow-up turn that ends on a provider limit did not act on its
	// notes: they stay due (it still counts against the day's cap).
	carry(true, got.Notes[0].Key)
	limitReply := models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeAgent, Sender: "lead",
		Metadata: models.MessageMetadata{Error: "You've hit your 5-hour limit · resets 4:50am"}}
	if err := f.store.AppendChatMessages(ctx, conversation, []collaborationapi.ChatEntry{{Message: limitReply}}); err != nil {
		t.Fatal(err)
	}
	if failed := awaitNotes(t, f.service, plan.ID, 1); !failed.Due || failed.Today != 1 {
		t.Fatalf("after a failed follow-up: %+v", failed)
	}
	carry(true, got.Notes[0].Key)
	if after := awaitNotes(t, f.service, plan.ID, 0); after.Due || after.Today != 2 {
		t.Fatalf("after the follow-up: %+v", after)
	}
	// The cap counts automatic turns only; the Owner's own messages do not.
	carry(false)
	for range FollowUpCap - 2 {
		carry(true)
	}
	f.view(second, executionapi.Execution{Execution: models.Execution{Phase: models.ExecutionPhaseStopped, Metadata: models.ExecutionMetadata{Cause: models.ExecutionCauseShutdown}}, Attempt: 1})
	f.service.IssueChanged(second)
	capped := awaitNotes(t, f.service, plan.ID, 1)
	if capped.Today != FollowUpCap || capped.Due || !strings.Contains(capped.Notes[0].Text, "application shutdown") || !strings.Contains(capped.Notes[0].Text, "--continue") {
		t.Fatalf("capped = %+v", capped)
	}
}

func TestEventsTheLeadNeedsNoNoteFor(t *testing.T) {
	plan := models.Document{UID: "p", Key: "AEP-PLAN-1"}
	issue := func(status models.IssueStatus) workapi.Issue {
		return workapi.Issue{Issue: models.Issue{ID: 4, Key: "AEP-4", Status: status}}
	}
	for name, e := range map[string]executionapi.Execution{
		"never started":         {},
		"running":               {Execution: models.Execution{ID: 1, Phase: models.ExecutionPhaseRunning}, Active: true},
		"in review, no verdict": {Execution: models.Execution{ID: 1, Phase: models.ExecutionPhaseInReview}},
		"stopped by a person":   {Execution: models.Execution{ID: 1, Phase: models.ExecutionPhaseStopped, Metadata: models.ExecutionMetadata{Cause: models.ExecutionCauseOwnerStop}}},
	} {
		if event, ok := eventOf(plan, (issue(models.IssueStatusInProgress)), e); ok {
			t.Errorf("%s: event %+v", name, event)
		}
	}
	if event, ok := eventOf(plan, (issue(models.IssueStatusDone)), executionapi.Execution{}); !ok || event.kind != "accepted" {
		t.Errorf("done issue: %+v, %v", event, ok)
	}
	escalated := executionapi.Execution{Execution: models.Execution{ID: 1, Phase: models.ExecutionPhaseStopped, Metadata: models.ExecutionMetadata{Cause: models.ExecutionCauseEscalation}}}
	if event, ok := eventOf(plan, (issue(models.IssueStatusInProgress)), escalated); !ok || !strings.Contains(event.text, "Director's decision") {
		t.Errorf("escalation: %+v, %v", event, ok)
	}
}
