package execution_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const leadName = "lead-alex"

const leadLabel = "Message from the Lead (" + leadName + "), not the Director: "

func TestLeadMessageWhileRunningIsQueuedThenDeliveredLabelledAtTheNextTurn(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	hung := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, hung))
	f.Start(t)
	<-hung
	turns := len(f.AssigneeAdapter().Specs())

	id := uuid.NewString()
	result, err := f.Service.LeadMessage(ctx, f.IssueID, leadName, "", id, "use the existing helper")
	if err != nil || result.Disposition != "queued" {
		t.Fatalf("lead message during a turn: %+v %v", result, err)
	}
	if got := len(f.AssigneeAdapter().Specs()); got != turns || f.View(t).PendingComments != 1 {
		t.Fatalf("turns %d -> %d, pending %d", turns, got, f.View(t).PendingComments)
	}

	f.Restart(t)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	done := f.Wait(t, models.ExecutionPhaseInReview)
	delivered := 0
	for _, spec := range f.AssigneeAdapter().Specs() {
		if strings.Contains(spec.Prompt, leadLabel+"use the existing helper") {
			delivered++
		}
	}
	if delivered != 1 || done.PendingComments != 0 {
		t.Fatalf("delivered %d times, pending %d", delivered, done.PendingComments)
	}
	stored := fromDirector(conversation(t, f), id)
	if len(stored) != 1 || stored[0].SenderType != models.SenderTypeAgent || stored[0].Sender != leadName {
		t.Fatalf("stored message = %+v", stored)
	}
}

func TestLeadMessageOnAReviewedExecutionStartsOneRevisionTurnAndKeepsTheRounds(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewed := runToReview(t, f)
	turns, reviews := len(f.AssigneeAdapter().Specs()), len(f.ReviewerAdapter().Specs())

	f.AssigneeAdapter().Queue(f.Reply("Understood."))
	id := uuid.NewString()
	result, err := f.Service.LeadMessage(ctx, f.IssueID, leadName, reviewed.Assignee.Username, id, "please also cover the empty case")
	if err != nil || result.Disposition != "started" || len(result.Recipients) != 1 || result.Recipients[0] != reviewed.Assignee.Username {
		t.Fatalf("lead message on a reviewed execution: %+v %v", result, err)
	}
	again := f.Wait(t, models.ExecutionPhaseInReview)
	specs := f.AssigneeAdapter().Specs()
	if len(specs) != turns+1 || len(f.ReviewerAdapter().Specs()) != reviews {
		t.Fatalf("assignee turns %d -> %d, reviewer turns %d -> %d", turns, len(specs), reviews, len(f.ReviewerAdapter().Specs()))
	}
	if prompt := specs[len(specs)-1].Prompt; !strings.Contains(prompt, leadLabel+"please also cover the empty case") || strings.Contains(prompt, "Director message(s) for you") {
		t.Fatalf("revision prompt:\n%s", prompt)
	}
	if again.Metadata.ReviewRounds != reviewed.Metadata.ReviewRounds {
		t.Fatalf("rounds %d -> %d", reviewed.Metadata.ReviewRounds, again.Metadata.ReviewRounds)
	}

	replay, err := f.Service.LeadMessage(ctx, f.IssueID, leadName, reviewed.Assignee.Username, id, "please also cover the empty case")
	if err != nil || replay.Disposition == "" {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	if got := fromDirector(conversation(t, f), id); len(got) != 1 {
		t.Fatalf("a repeated key stored %d messages", len(got))
	}
	if got := len(f.AssigneeAdapter().Specs()); got != turns+1 {
		t.Fatalf("a repeated key started a turn: %d -> %d", turns+1, got)
	}
	if _, err := f.Service.LeadMessage(ctx, f.IssueID, leadName, reviewed.Assignee.Username, id, "a different body"); !errors.Is(err, erp.Conflict) {
		t.Fatalf("same key, other body: %v", err)
	}
}

func TestLeadMessagesCannotLoopPastTheReviewRoundCap(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewer := execfixture.KindOf(f.Harnesses.ReviewerHarness)
	for _, content := range []string{"one\n", "two\n"} {
		f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": content}))
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, nil))
	}
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(reviewer)))
	f.Start(t)
	reviewed := f.Wait(t, models.ExecutionPhaseInReview)
	if reviewed.Metadata.ReviewRounds != 3 {
		t.Fatalf("setup: review rounds = %d", reviewed.Metadata.ReviewRounds)
	}

	// The Lead's message makes the assignee change the code and the reviewer
	// ask for changes again: that is round 4, past the cap of 3. A Director comment
	// would start fresh rounds; a Lead message must not.
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "lead driven\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, nil))
	if _, err := f.Service.LeadMessage(ctx, f.IssueID, leadName, "", uuid.NewString(), "rewrite the greeting"); err != nil {
		t.Fatal(err)
	}
	failed := f.Wait(t, models.ExecutionPhaseFailed)
	if failed.Metadata.Error != erp.IssueReviewRounds.Error() || failed.Metadata.ReviewRounds != 4 {
		t.Fatalf("error %q, rounds %d", failed.Metadata.Error, failed.Metadata.ReviewRounds)
	}
}

func TestLeadMessageIsRefusedWhereNothingCanTakeItAndStoresNothing(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	id := uuid.NewString()
	if _, err := f.Service.LeadMessage(ctx, f.IssueID, leadName, "", id, "nobody runs yet"); err == nil {
		t.Fatal("a Lead message without an execution was accepted")
	}
	runToReview(t, f)
	if _, err := f.Service.LeadMessage(ctx, f.IssueID, leadName, "nobody", uuid.NewString(), "to a stranger"); err == nil {
		t.Fatal("an unknown recipient was accepted")
	}
	if _, err := f.Service.LeadMessage(ctx, f.IssueID, leadName, "", "not-a-uuid", "bad key"); err == nil {
		t.Fatal("a malformed key was accepted")
	}
	for _, m := range conversation(t, f) {
		if m.Metadata.Lead {
			t.Fatalf("a refused request stored a Lead message: %+v", m)
		}
	}
}
