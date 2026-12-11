package execution_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestTypedSteeringReachesOnlyTheChosenParticipantAndResumesItsSession(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewed := runToReview(t, f)
	developerTurns, reviewerTurns := len(f.AssigneeAdapter().Specs()), len(f.ReviewerAdapter().Specs())

	// A message for the Reviewer starts only the Reviewer, in its own session.
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	result, err := f.Service.SendConversationMessage(ctx, f.IssueID, uuid.NewString(), "reviewer: recheck the lib change", 1, []string{reviewed.Reviewer.ID})
	if err != nil || result.Delivery != "started" || len(result.Recipients) != 1 || result.Recipients[0] != reviewed.Reviewer.Username {
		t.Fatalf("message to the reviewer: %+v %v", result, err)
	}
	f.Wait(t, issues.PhaseInReview)
	if got := len(f.AssigneeAdapter().Specs()); got != developerTurns {
		t.Fatalf("the Developer ran %d extra turns for a message to the Reviewer", got-developerTurns)
	}
	reviewerSpecs := f.ReviewerAdapter().Specs()
	if len(reviewerSpecs) != reviewerTurns+1 {
		t.Fatalf("the Reviewer ran %d turns, want 1 more", len(reviewerSpecs)-reviewerTurns)
	}
	toReviewer := reviewerSpecs[len(reviewerSpecs)-1]
	if !strings.Contains(toReviewer.Prompt, "reviewer: recheck the lib change") {
		t.Fatalf("the Reviewer did not receive the message:\n%s", toReviewer.Prompt)
	}
	if toReviewer.NativeSessionID == "" {
		t.Fatal("the Reviewer's continuation started a new native session instead of resuming")
	}

	// A message for the Developer reaches the Developer and resumes its own
	// session, not the Reviewer's.
	f.AssigneeAdapter().Queue(f.Reply("Only the greeting changed."))
	if _, err := f.Service.SendConversationMessage(ctx, f.IssueID, uuid.NewString(), "developer: what changed?", 1, []string{reviewed.Assignee.ID}); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, issues.PhaseInReview)
	developerSpecs := f.AssigneeAdapter().Specs()
	toDeveloper := developerSpecs[len(developerSpecs)-1]
	if len(developerSpecs) != developerTurns+1 || !strings.Contains(toDeveloper.Prompt, "developer: what changed?") {
		t.Fatalf("the Developer's turn: %d turns, prompt:\n%s", len(developerSpecs)-developerTurns, toDeveloper.Prompt)
	}
	if toDeveloper.NativeSessionID == "" || toDeveloper.NativeSessionID == toReviewer.NativeSessionID {
		t.Fatalf("session continuity: developer %q, reviewer %q", toDeveloper.NativeSessionID, toReviewer.NativeSessionID)
	}
	for _, spec := range developerSpecs {
		if strings.Contains(spec.Prompt, "reviewer: recheck") {
			t.Fatal("a message for the Reviewer leaked into the Developer's prompt")
		}
	}
	for _, spec := range f.ReviewerAdapter().Specs() {
		if strings.Contains(spec.Prompt, "developer: what changed?") {
			t.Fatal("a message for the Developer leaked into the Reviewer's prompt")
		}
	}
}

// An answer that changes no file keeps the snapshot the Reviewer approved, so
// the Director can still accept it.
func TestAnswerWithoutCodeChangeKeepsTheReviewedSnapshot(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewed := runToReview(t, f)
	f.AssigneeAdapter().Queue(f.Reply("Only the greeting changed."))
	if _, err := f.Service.SendConversationMessage(ctx, f.IssueID, uuid.NewString(), "developer: what changed?", 1, []string{reviewed.Assignee.ID}); err != nil {
		t.Fatal(err)
	}
	answered := f.Wait(t, issues.PhaseInReview)
	for i, repository := range answered.Repositories {
		if repository.SnapshotCommit != reviewed.Repositories[i].SnapshotCommit || repository.PatchSHA256 != reviewed.Repositories[i].PatchSHA256 {
			t.Fatalf("repository %d: snapshot %s -> %s", i, reviewed.Repositories[i].SnapshotCommit, repository.SnapshotCommit)
		}
	}
	if answered.ApprovedReview != reviewed.ApprovedReview {
		t.Fatal("an answer without a code change withdrew the approval")
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, ""); err != nil {
		t.Fatalf("accept after an answer: %v", err)
	}
}

func TestSteeringWhileRunningQueuesOnceAndSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	hung := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, hung))
	running := f.Start(t)
	<-hung
	turns := len(f.AssigneeAdapter().Specs())

	// The turn in progress is never joined by a second one. The message waits
	// durably for the Developer's next turn.
	id := uuid.NewString()
	result, err := f.Service.SendConversationMessage(ctx, f.IssueID, id, "developer: also keep the greeting", 1, []string{running.Assignee.ID})
	if err != nil || result.Delivery != "queued" {
		t.Fatalf("message during a turn: %+v %v", result, err)
	}
	if got := len(f.AssigneeAdapter().Specs()); got != turns || f.View(t).PendingComments != 1 {
		t.Fatalf("turns %d -> %d, pending %d", turns, got, f.View(t).PendingComments)
	}

	// The application stops. The message is still waiting after recovery.
	f.Restart(t)
	recovered := f.View(t)
	if (recovered.Phase != issues.PhaseStopped && recovered.Phase != issues.PhaseInterrupted) || recovered.PendingComments != 1 {
		t.Fatalf("after restart: %s, pending %d", recovered.Phase, recovered.PendingComments)
	}
	replay, err := f.Service.SendConversationMessage(ctx, f.IssueID, id, "developer: also keep the greeting", 1, []string{running.Assignee.ID})
	if err != nil || replay.Delivery != "queued" {
		t.Fatalf("replay after restart: %+v %v", replay, err)
	}

	// The retry delivers it once, into the Developer's own resumed session.
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	done := f.Wait(t, issues.PhaseInReview)
	delivered := 0
	for _, spec := range f.AssigneeAdapter().Specs() {
		delivered += strings.Count(spec.Prompt, "developer: also keep the greeting")
	}
	if delivered != 1 || done.PendingComments != 0 {
		t.Fatalf("delivered %d times, pending %d", delivered, done.PendingComments)
	}
	if got := fromDirector(conversation(t, f), id); len(got) != 1 || got[0].Attempt != 1 {
		t.Fatalf("conversation holds the message %+v", got)
	}
}

func TestSteeringRefusesStaleTargetsClosedConversationsAndChangedRequests(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewed := runToReview(t, f)
	assignee, reviewer := reviewed.Assignee.ID, reviewed.Reviewer.ID
	send := func(id, body string, attempt int, agents ...string) (issues.CommentResult, error) {
		return f.Service.SendConversationMessage(ctx, f.IssueID, id, body, attempt, agents)
	}

	// A historical attempt, an unknown participant, a repeated one and a missing
	// attempt are refused, and nothing reaches the conversation.
	before := len(conversation(t, f))
	for name, call := range map[string]func() error{
		"historical attempt": func() error { _, err := send(uuid.NewString(), "x", 2, assignee); return err },
		"unknown agent":      func() error { _, err := send(uuid.NewString(), "x", 1, "not-a-participant"); return err },
		"repeated agent":     func() error { _, err := send(uuid.NewString(), "x", 1, assignee, assignee); return err },
		"no attempt":         func() error { _, err := send(uuid.NewString(), "x", 0, assignee); return err },
	} {
		if err := call(); !errors.Is(err, issues.ErrInvalidRequest) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if got := len(conversation(t, f)); got != before {
		t.Fatalf("a refused message reached the conversation: %d -> %d", before, got)
	}

	// A repeated request answers as the first did and starts nothing; the same
	// ID for another message or another participant is refused.
	id := uuid.NewString()
	f.AssigneeAdapter().Queue(f.Reply("Only the greeting changed."))
	first, err := send(id, "developer: what changed?", 1, assignee)
	if err != nil || first.Delivery != "started" {
		t.Fatalf("first send: %+v %v", first, err)
	}
	f.Wait(t, issues.PhaseInReview)
	turns := len(f.AssigneeAdapter().Specs())
	if again, err := send(id, "developer: what changed?", 1, assignee); err != nil || again.Delivery != "started" || len(again.Recipients) != 1 {
		t.Fatalf("repeat: %+v %v", again, err)
	}
	if _, err := send(id, "a different question", 1, assignee); !errors.Is(err, erp.Conflict) {
		t.Fatalf("same ID, other body: %v", err)
	}
	if _, err := send(id, "developer: what changed?", 1, reviewer); !errors.Is(err, erp.Conflict) {
		t.Fatalf("same ID, other participant: %v", err)
	}
	if got := len(f.AssigneeAdapter().Specs()); got != turns {
		t.Fatalf("a repeated request started %d more turns", got-turns)
	}
	if got := fromDirector(conversation(t, f), id); len(got) != 1 {
		t.Fatalf("the request created %d messages", len(got))
	}

	// An archived conversation is read-only, also after a restart.
	if _, err := f.Service.Accept(ctx, f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	f.Restart(t)
	archived := len(conversation(t, f))
	if _, err := send(uuid.NewString(), "after acceptance", 1, assignee); !errors.Is(err, issues.ErrInvalidRequest) {
		t.Fatalf("message to an archived conversation: %v", err)
	}
	if _, err := f.Service.Comment(ctx, f.IssueID, uuid.NewString(), "@dev after acceptance"); !errors.Is(err, issues.ErrInvalidRequest) {
		t.Fatalf("comment on an archived conversation: %v", err)
	}
	if after := len(conversation(t, f)); after != archived {
		t.Fatalf("an archived conversation changed: %d -> %d messages", archived, after)
	}
}

// deliveriesOf returns the delivery states the conversation shows for a request.
func deliveriesOf(t *testing.T, f *execfixture.Fixture, requestID string) []store.MessageDelivery {
	t.Helper()
	found := fromDirector(conversation(t, f), requestID)
	if len(found) != 1 {
		t.Fatalf("request %s has %d messages", requestID, len(found))
	}
	return found[0].Deliveries
}

func TestMessageDeliveryStatusFollowsTheCarryingTurn(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	hung := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, hung))
	running := f.Start(t)
	<-hung

	// Written during a turn, the message is queued for the Developer only.
	first := uuid.NewString()
	if _, err := f.Service.SendConversationMessage(ctx, f.IssueID, first, "developer: keep the greeting", 1, []string{running.Assignee.ID}); err != nil {
		t.Fatal(err)
	}
	want := func(label string, got []store.MessageDelivery, status string) {
		t.Helper()
		if len(got) != 1 || got[0].Recipient != running.Assignee.Username || got[0].Status != status {
			t.Fatalf("%s: deliveries = %+v, want %s for %s", label, got, status, running.Assignee.Username)
		}
	}
	want("queued", deliveriesOf(t, f, first), store.MessageDeliveryQueued)

	// The queue is durable: the message is still queued after the application restarts.
	f.Restart(t)
	want("after restart", deliveriesOf(t, f, first), store.MessageDeliveryQueued)

	// The turn that carries it fails, so the delivery fails with the reason and
	// the message stays queued in the checkpoint.
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	failed := f.Wait(t, issues.PhaseFailed)
	got := deliveriesOf(t, f, first)
	want("failed turn", got, store.MessageDeliveryFailed)
	if got[0].Error == "" || failed.PendingComments != 1 {
		t.Fatalf("failure reason %q, pending %d", got[0].Error, failed.PendingComments)
	}

	// Retrying the execution is the safe retry: the same message is carried once more.
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	reviewed := f.Wait(t, issues.PhaseInReview)
	got = deliveriesOf(t, f, first)
	want("retried", got, store.MessageDeliveryDelivered)
	if got[0].Error != "" || len(fromDirector(conversation(t, f), first)) != 1 {
		t.Fatalf("a delivered message keeps a failure reason or was duplicated: %+v", got)
	}

	// Recipients are tracked independently: a message for the Reviewer does not
	// change the Developer's, and it waits for the Reviewer's own turn.
	second := uuid.NewString()
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	if _, err := f.Service.SendConversationMessage(ctx, f.IssueID, second, "reviewer: recheck", reviewed.Attempt, []string{reviewed.Reviewer.ID}); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, issues.PhaseInReview)
	if d := deliveriesOf(t, f, second); len(d) != 1 || d[0].Recipient != reviewed.Reviewer.Username || d[0].Status != store.MessageDeliveryDelivered {
		t.Fatalf("reviewer delivery = %+v", d)
	}
	want("developer unchanged", deliveriesOf(t, f, first), store.MessageDeliveryDelivered)

	// A message nobody is addressed in has no delivery to track.
	note := uuid.NewString()
	if _, err := f.Service.SendConversationMessage(ctx, f.IssueID, note, "a note for the log", reviewed.Attempt, nil); err != nil {
		t.Fatal(err)
	}
	if d := deliveriesOf(t, f, note); len(d) != 0 {
		t.Fatalf("a note with no recipient has deliveries %+v", d)
	}
}

// A Director message that asks for a change after the handoff is answered in
// one Developer turn: the prompt carries the submit step, so the runtime does
// not need a second "complete handoff" turn (BM-3, AEP-16: 110k cached tokens).
func TestAnswerAfterHandoffCarriesTheResubmitStepAndNeedsNoReminderTurn(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewed := runToReview(t, f)
	before := len(f.AssigneeAdapter().Specs())

	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "changed after the handoff\n"}))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	if _, err := f.Service.SendConversationMessage(ctx, f.IssueID, uuid.NewString(), "developer: change the greeting", 1, []string{reviewed.Assignee.ID}); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, issues.PhaseInReview)

	specs := f.AssigneeAdapter().Specs()[before:]
	if len(specs) != 1 {
		t.Fatalf("the answer took %d Developer turns, want 1 (no reminder turn)", len(specs))
	}
	for _, want := range []string{`status "SUBMITTED"`, "send_message to", "the change is reviewed again"} {
		if !strings.Contains(specs[0].Prompt, want) {
			t.Errorf("the respond prompt after a handoff lacks %q:\n%s", want, specs[0].Prompt)
		}
	}
	for _, run := range f.View(t).Runs {
		if run.Purpose == "complete handoff" {
			t.Fatalf("a reminder turn ran: %+v", run)
		}
	}
}
