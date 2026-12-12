package execution_test

import (
	"context"
	"testing"
	"time"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/google/uuid"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// within fails the test when call does not return in time. A deadlocked service
// would otherwise hang the test binary until its global timeout.
func within(t *testing.T, what string, call func() error) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- call() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("%s did not return: the issue service is blocked", what)
	}
}

// D-01: a Director comment inserts its message while holding the issue
// service's lock, and the collaboration runner's message observer is the issue
// service itself. The observer must not take that lock again. The fixture runs
// the application's wiring (runner.OnMessage(service.ObjectiveChanged)).
func TestCommentOnAnExecutedIssueNeverBlocksTheService(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	view := runToReview(t, f)
	issue, err := f.DB.WorkingIssue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}

	reads := func(label string) {
		t.Helper()
		within(t, label+": Get", func() error { _, err := f.Service.Get(ctx, f.IssueID); return err })
		within(t, label+": List", func() error { _, err := f.Service.List(ctx); return err })
		within(t, label+": Conversation", func() error {
			_, err := f.Conversations.Page(ctx, issue.Project, f.IssueID, 0, 0, 50)
			return err
		})
	}

	// A plain comment reaches no agent and starts nothing.
	plain := uuid.NewString()
	within(t, "plain comment", func() error {
		result, err := f.Service.Comment(ctx, f.IssueID, plain, "a plain note for the record")
		if err == nil && result.Delivery != "recorded" {
			t.Errorf("plain comment delivery = %q", result.Delivery)
		}
		return err
	})
	reads("after a plain comment")

	// A mention of the Developer on a result in review starts its turn and
	// records one delivery for it.
	f.AssigneeAdapter().Queue(f.Reply("Noted."))
	mention := uuid.NewString()
	within(t, "mention", func() error {
		result, err := f.Service.Comment(ctx, f.IssueID, mention, "@"+view.Assignee.Username+" please confirm the change")
		if err == nil && result.Delivery != "started" {
			t.Errorf("mention delivery = %q", result.Delivery)
		}
		return err
	})
	reads("after a mention")
	f.Wait(t, workflowapi.PhaseInReview)
	assertDelivered(t, f, mention, view.Assignee.Username)

	// The same holds after a restart over the same data.
	f.Restart(t)
	f.AssigneeAdapter().Queue(f.Reply("Still fine."))
	again := uuid.NewString()
	within(t, "mention after restart", func() error {
		_, err := f.Service.Comment(ctx, f.IssueID, again, "@"+view.Assignee.Username+" once more")
		return err
	})
	reads("after a restart")
	f.Wait(t, workflowapi.PhaseInReview)
	assertDelivered(t, f, again, view.Assignee.Username)
	if n := len(fromDirector(conversation(t, f), plain)); n != 1 {
		t.Fatalf("plain comment stored %d times", n)
	}
}

func assertDelivered(t *testing.T, f *execfixture.Fixture, requestID, recipient string) {
	t.Helper()
	found := fromDirector(conversation(t, f), requestID)
	if len(found) != 1 {
		t.Fatalf("request %s stored %d times", requestID, len(found))
	}
	deliveries := found[0].Deliveries
	if len(deliveries) != 1 || deliveries[0].Recipient != recipient || deliveries[0].Status != collmodel.MessageDeliveryDelivered {
		t.Fatalf("deliveries of %s = %+v, want one DELIVERED to %s", requestID, deliveries, recipient)
	}
}
