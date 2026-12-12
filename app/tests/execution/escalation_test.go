package execution_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/google/uuid"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// An escalation asks the Director for a decision. It is not an execution
// failure: it does not count toward the retry limit, it resumes only with the
// Director's decision, and it resumes the same worktree and native session
// with the spend, history and safeguards it already had.

// blockedTurn is an assignee turn that reports a blocker outside its control.
// Its usage is the Codex session total after the turn.
func blockedTurn(f *execfixture.Fixture, n int64) agentmock.Response {
	r := f.Implement(map[string]string{"0/hello.txt": "partial\n"}, cumulativeUsage(agent.Codex, 100*n, 10*n, ptr(0.01*float64(n))))
	r.Result.FinalText = "BLOCKED: the issue does not say which API version to target"
	return r
}

// decide is the Director's decision, addressed to the assignee.
func decide(t *testing.T, f *execfixture.Fixture, body string) {
	t.Helper()
	result, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), "@dev "+body)
	if err != nil || result.Delivery != "on_retry" {
		t.Fatalf("decision: %+v, %v", result, err)
	}
}

func requireEscalated(t *testing.T, view workflowapi.Execution, attempts ...int) {
	t.Helper()
	if view.Phase != workflowapi.PhaseFailed || view.Cause != workflowapi.CauseEscalation || !slices.Equal(view.EscalatedAttempts, attempts) {
		t.Fatalf("phase %s, cause %q, escalated attempts %v; want %v", view.Phase, view.Cause, view.EscalatedAttempts, attempts)
	}
}

func TestEscalationsResumeOnlyWithADecisionAndDoNotUseAttempts(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: team.HarnessCodex,
		ReviewerHarness: team.HarnessClaude,
		Description:     testCriteria,
	})
	ctx := context.Background()
	f.AssigneeAdapter().Queue(blockedTurn(f, 1))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseFailed)
	requireEscalated(t, f.View(t), 1)

	// Four escalations in a row: more than the retry limit of three attempts.
	for n := 2; n <= 4; n++ {
		// Without a decision the escalation does not resume, and nothing runs.
		turns := len(f.AssigneeAdapter().Specs())
		if _, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueEscalationNeedsDecision) {
			t.Fatalf("resume %d without a decision: %v", n, err)
		}
		if len(f.AssigneeAdapter().Specs()) != turns {
			t.Fatal("a refused resume started a turn")
		}
		if n == 3 {
			// The escalation and its refusal survive a restart.
			f.Restart(t)
			requireEscalated(t, f.View(t), 1, 2)
			if _, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueEscalationNeedsDecision) {
				t.Fatalf("resume after restart without a decision: %v", err)
			}
		}
		decide(t, f, "target API version 2")
		f.AssigneeAdapter().Queue(blockedTurn(f, int64(n)))
		f.Start(t)
		f.Wait(t, workflowapi.PhaseFailed)
		attempts := make([]int, n)
		for i := range attempts {
			attempts[i] = i + 1
		}
		requireEscalated(t, f.View(t), attempts...)
	}

	decide(t, f, "API version 2 is final; finish the change")
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Codex, 500, 50, ptr(0.05))))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	if view.Attempt != 5 || view.Cause != "" || !slices.Equal(view.EscalatedAttempts, []int{1, 2, 3, 4}) {
		t.Fatalf("attempt %d, cause %q, escalated %v", view.Attempt, view.Cause, view.EscalatedAttempts)
	}

	// Every attempt continued the first worktree and native session.
	specs := f.AssigneeAdapter().Specs()
	if len(specs) != 5 {
		t.Fatalf("assignee turns = %d", len(specs))
	}
	for i, spec := range specs[1:] {
		if spec.Workdir != specs[0].Workdir || spec.SessionID != specs[0].SessionID || spec.NativeSessionID == "" {
			t.Fatalf("turn %d did not resume the first session: %+v", i+2, spec)
		}
	}
	// Each decision reached the assignee's resumed turn.
	for i, spec := range specs[1:] {
		want := "target API version 2"
		if i == 3 {
			want = "API version 2 is final"
		}
		if !strings.Contains(spec.Prompt, want) {
			t.Fatalf("turn %d prompt lacks the decision %q:\n%s", i+2, want, spec.Prompt)
		}
	}

	// One objective holds every attempt, and its spend is the session's
	// total: nothing was reset by the resumes.
	spend, err := f.DB.ObjectiveSpend(ctx, view.ObjectiveID)
	if err != nil || spend.CostMicroUSD != 50_000 || spend.UnreportedRecords != 0 {
		t.Fatalf("spend = %+v, %v", spend, err)
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, "verified"); err != nil {
		t.Fatal(err)
	}
}

// Failures still count, escalations do not: two failures and one escalation
// leave one more retry, and a failure needs no decision to retry.
func TestFailuresStillCountBesideEscalations(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: team.HarnessCodex,
		ReviewerHarness: team.HarnessClaude,
		Description:     testCriteria,
	})
	ctx := context.Background()
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	if view := f.Wait(t, workflowapi.PhaseFailed); view.Cause != "" {
		t.Fatalf("a native failure is not an escalation: %q", view.Cause)
	}
	f.AssigneeAdapter().Queue(blockedTurn(f, 1))
	f.Start(t) // a failure retries without a decision
	f.Wait(t, workflowapi.PhaseFailed)
	requireEscalated(t, f.View(t), 2)

	decide(t, f, "use version 2")
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	if view := f.Wait(t, workflowapi.PhaseFailed); view.Cause != "" || !slices.Equal(view.EscalatedAttempts, []int{2}) {
		t.Fatalf("cause %q, escalated %v", view.Cause, view.EscalatedAttempts)
	}
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t) // attempt 4: the third counted attempt
	f.Wait(t, workflowapi.PhaseFailed)
	if _, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueAttemptsExhausted) {
		t.Fatalf("after three failures: %v", err)
	}
}

// Only a disagreement the Director must settle escalates. An unchanged
// resubmission without a dispute is no progress, and exhausted rounds are a
// guardrail: both stay failures that count.
func TestOnlyADisputeOrABlockerEscalates(t *testing.T) {
	cases := []struct {
		name    string
		handoff string
		cause   workflowapi.Cause
	}{
		{name: "disputed", handoff: disputeHandoff, cause: workflowapi.CauseEscalation},
		{name: "no progress", handoff: "Resubmitted.", cause: ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria})
			reviewer := kindOf(f.Harnesses.ReviewerHarness)
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
			f.AssigneeAdapter().Queue(resubmit(c.handoff, nil))
			f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
			f.Start(t)
			view := f.Wait(t, workflowapi.PhaseFailed)
			if view.Error != erp.IssueReviewUnresolved.Error() || view.Cause != c.cause {
				t.Fatalf("error %q, cause %q", view.Error, view.Cause)
			}
		})
	}
	t.Run("rounds exhausted", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Description: testCriteria})
		for _, content := range []string{"one\n", "two\n", "three\n"} {
			f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": content}))
			f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, ac1Failed, nil))
		}
		f.Start(t)
		if view := f.Wait(t, workflowapi.PhaseFailed); view.Error != erp.IssueReviewRounds.Error() || view.Cause != "" {
			t.Fatalf("error %q, cause %q", view.Error, view.Cause)
		}
	})
}

// A fresh start is the Director's other decision: it needs no comment, and it
// keeps the escalated attempts in the record.
func TestFreshStartAfterAnEscalationKeepsItsRecord(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: team.HarnessCodex,
		ReviewerHarness: team.HarnessClaude,
		Description:     testCriteria,
	})
	f.AssigneeAdapter().Queue(blockedTurn(f, 1))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseFailed)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Claude)))
	if _, err := f.Service.Start(context.Background(), workflowapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	view := f.Wait(t, workflowapi.PhaseInReview)
	if view.Attempt != 2 || view.FirstAttempt != 2 || !slices.Equal(view.EscalatedAttempts, []int{1}) {
		t.Fatalf("attempt %d, first %d, escalated %v", view.Attempt, view.FirstAttempt, view.EscalatedAttempts)
	}
}
