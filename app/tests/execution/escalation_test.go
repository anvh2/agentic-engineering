package execution_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/google/uuid"
)

func blockedTurn(f *execfixture.Fixture, n int64) agentmock.Response {
	r := f.Implement(map[string]string{"0/hello.txt": "partial\n"}, cumulativeUsage(agent.Codex, 100*n, 10*n, ptr(0.01*float64(n))))
	r.Result.FinalText = "BLOCKED: the issue does not say which API version to target"
	return r
}

func decide(t *testing.T, f *execfixture.Fixture, body string) {
	t.Helper()
	result, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), "@dev "+body)
	if err != nil || result.Disposition != "on_retry" {
		t.Fatalf("decision: %+v, %v", result, err)
	}
}

func requireEscalated(t *testing.T, view executionapi.Execution, attempts ...int) {
	t.Helper()
	if view.Phase != models.ExecutionPhaseFailed || view.Metadata.Cause != models.ExecutionCauseEscalation || !slices.Equal(view.Metadata.EscalatedAttemptNumbers, attempts) {
		t.Fatalf("phase %s, cause %q, escalated attempts %v; want %v", view.Phase, view.Metadata.Cause, view.Metadata.EscalatedAttemptNumbers, attempts)
	}
}

func TestEscalationsResumeOnlyWithADecisionAndDoNotUseAttempts(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: models.HarnessCodex,
		ReviewerHarness: models.HarnessClaude,
		Description:     testCriteria,
	})
	ctx := context.Background()
	f.AssigneeAdapter().Queue(blockedTurn(f, 1))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	requireEscalated(t, f.View(t), 1)

	for n := 2; n <= 4; n++ {
		turns := len(f.AssigneeAdapter().Specs())
		if _, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueEscalationNeedsDecision) {
			t.Fatalf("resume %d without a decision: %v", n, err)
		}
		if len(f.AssigneeAdapter().Specs()) != turns {
			t.Fatal("a refused resume started a turn")
		}
		if n == 3 {
			f.Restart(t)
			requireEscalated(t, f.View(t), 1, 2)
			if _, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueEscalationNeedsDecision) {
				t.Fatalf("resume after restart without a decision: %v", err)
			}
		}
		decide(t, f, "target API version 2")
		f.AssigneeAdapter().Queue(blockedTurn(f, int64(n)))
		f.Start(t)
		f.Wait(t, models.ExecutionPhaseFailed)
		attempts := make([]int, n)
		for i := range attempts {
			attempts[i] = i + 1
		}
		requireEscalated(t, f.View(t), attempts...)
	}

	decide(t, f, "API version 2 is final; finish the change")
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Codex, 500, 50, ptr(0.05))))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if view.Attempt != 5 || view.Metadata.Cause != "" || !slices.Equal(view.Metadata.EscalatedAttemptNumbers, []int{1, 2, 3, 4}) {
		t.Fatalf("attempt %d, cause %q, escalated %v", view.Attempt, view.Metadata.Cause, view.Metadata.EscalatedAttemptNumbers)
	}

	specs := f.AssigneeAdapter().Specs()
	if len(specs) != 5 {
		t.Fatalf("assignee turns = %d", len(specs))
	}
	for i, spec := range specs[1:] {
		if spec.Workdir != specs[0].Workdir || spec.SessionID != specs[0].SessionID || spec.NativeSessionID == "" {
			t.Fatalf("turn %d did not resume the first session: %+v", i+2, spec)
		}
	}
	for i, spec := range specs[1:] {
		want := "target API version 2"
		if i == 3 {
			want = "API version 2 is final"
		}
		if !strings.Contains(spec.Prompt, want) {
			t.Fatalf("turn %d prompt lacks the decision %q:\n%s", i+2, want, spec.Prompt)
		}
	}

	spend, err := f.DB.ExecutionSpend(ctx, view.ID)
	if err != nil || spend.CostMicroUSD != 50_000 || spend.UnreportedRecords != 0 {
		t.Fatalf("spend = %+v, %v", spend, err)
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, "verified"); err != nil {
		t.Fatal(err)
	}
}

func TestFailuresStillCountBesideEscalations(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: models.HarnessCodex,
		ReviewerHarness: models.HarnessClaude,
		Description:     testCriteria,
	})
	ctx := context.Background()
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	if view := f.Wait(t, models.ExecutionPhaseFailed); view.Metadata.Cause != "" {
		t.Fatalf("a native failure is not an escalation: %q", view.Metadata.Cause)
	}
	f.AssigneeAdapter().Queue(blockedTurn(f, 1))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	requireEscalated(t, f.View(t), 2)

	decide(t, f, "use version 2")
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	if view := f.Wait(t, models.ExecutionPhaseFailed); view.Metadata.Cause != "" || !slices.Equal(view.Metadata.EscalatedAttemptNumbers, []int{2}) {
		t.Fatalf("cause %q, escalated %v", view.Metadata.Cause, view.Metadata.EscalatedAttemptNumbers)
	}
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	if _, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueAttemptsExhausted) {
		t.Fatalf("after three failures: %v", err)
	}
}

func TestOnlyADisputeOrABlockerEscalates(t *testing.T) {
	cases := []struct {
		name    string
		handoff string
		cause   models.ExecutionCause
	}{
		{name: "disputed", handoff: disputeHandoff, cause: models.ExecutionCauseEscalation},
		{name: "no progress", handoff: "Resubmitted.", cause: ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria})
			reviewer := execfixture.KindOf(f.Harnesses.ReviewerHarness)
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
			f.AssigneeAdapter().Queue(resubmit(c.handoff, nil))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
			f.Start(t)
			view := f.Wait(t, models.ExecutionPhaseFailed)
			if view.Metadata.Error != erp.IssueReviewUnresolved.Error() || view.Metadata.Cause != c.cause {
				t.Fatalf("error %q, cause %q", view.Metadata.Error, view.Metadata.Cause)
			}
		})
	}
	t.Run("rounds exhausted", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Description: testCriteria})
		for _, content := range []string{"one\n", "two\n", "three\n"} {
			f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": content}))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, nil))
		}
		f.Start(t)
		if view := f.Wait(t, models.ExecutionPhaseFailed); view.Metadata.Error != erp.IssueReviewRounds.Error() || view.Metadata.Cause != "" {
			t.Fatalf("error %q, cause %q", view.Metadata.Error, view.Metadata.Cause)
		}
	})
}

func TestFreshStartAfterAnEscalationKeepsItsRecord(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: models.HarnessCodex,
		ReviewerHarness: models.HarnessClaude,
		Description:     testCriteria,
	})
	f.AssigneeAdapter().Queue(blockedTurn(f, 1))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Claude)))
	if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if view.Attempt != 2 || view.Metadata.FirstAttemptNumber != 2 || !slices.Equal(view.Metadata.EscalatedAttemptNumbers, []int{1}) {
		t.Fatalf("attempt %d, first %d, escalated %v", view.Attempt, view.Metadata.FirstAttemptNumber, view.Metadata.EscalatedAttemptNumbers)
	}
}
