package execution_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// exhaustRetries stops one run with partial work and fails two retries, which
// spends every attempt of the current worktrees. It returns the first launch.
func exhaustRetries(t *testing.T, f *execfixture.Fixture) agent.TurnSpec {
	t.Helper()
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
	f.Start(t)
	first := <-started
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseStopped)
	for range 2 {
		f.AssigneeAdapter().QueueNativeError("provider unavailable")
		f.Start(t)
		f.Wait(t, workflowapi.PhaseFailed)
	}
	if _, err := f.Service.Start(context.Background(), workflowapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueAttemptsExhausted) {
		t.Fatalf("fourth attempt: %v", err)
	}
	return first
}

func TestFreshStartContinuesAnExhaustedIssue(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	first := exhaustRetries(t, f)
	before := f.View(t)

	// A changed scope blocks a retry but not a fresh start.
	ctx := context.Background()
	issue, err := f.DB.WorkingIssue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	issue.Description = "A clarified description."
	if _, err := f.Work.Save(ctx, issue); err != nil {
		t.Fatal(err)
	}

	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	view := f.Wait(t, workflowapi.PhaseInReview)

	launch := f.AssigneeAdapter().Specs()[3]
	if view.Attempt != 4 || view.FirstAttempt != 4 {
		t.Fatalf("attempt = %d, first = %d", view.Attempt, view.FirstAttempt)
	}
	if launch.Workdir == first.Workdir || launch.NativeSessionID != "" || launch.NewSessionID == first.NewSessionID {
		t.Fatalf("fresh start reused the old workspace or session: %+v", launch)
	}
	if strings.Contains(launch.Prompt, "retry in existing worktrees") {
		t.Fatalf("fresh start was prompted as a retry: %s", launch.Prompt)
	}
	// The abandoned worktree keeps its partial edit.
	if content, err := os.ReadFile(filepath.Join(first.Workdir, "hello.txt")); err != nil || string(content) != "partial\n" {
		t.Fatalf("earlier partial work was not preserved: %q %v", content, err)
	}
	if view.ObjectiveID == before.ObjectiveID || len(view.Runs) != len(before.Runs)+2 {
		t.Fatalf("objective %q, runs %d after %d", view.ObjectiveID, len(view.Runs), len(before.Runs))
	}
	for i, run := range before.Runs {
		got := view.Runs[i]
		if got.TurnID != run.TurnID || got.State != run.State || got.EvidencePath != run.EvidencePath {
			t.Fatalf("earlier run %d changed: %+v, was %+v", i, got, run)
		}
	}

	// The earlier cycle survives a restart, and acceptance still works.
	f.Restart(t)
	restored := f.View(t)
	if restored.Phase != workflowapi.PhaseInReview || len(restored.Runs) != len(view.Runs) || restored.FirstAttempt != 4 {
		t.Fatalf("after restart: %s, %d runs, first %d", restored.Phase, len(restored.Runs), restored.FirstAttempt)
	}
	listed, err := f.Service.List(ctx)
	if err != nil || len(listed) != 1 || len(listed[0].Runs) != len(view.Runs) {
		t.Fatalf("list: %v %+v", err, listed)
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	if f.IssueStatus(t) != workmodel.Done {
		t.Fatalf("issue status = %s", f.IssueStatus(t))
	}
}

func TestFreshStartWaitsForASurvivingProcess(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	failed := f.Wait(t, workflowapi.PhaseFailed)

	gitDir := strings.TrimSpace(execfixture.Git(t, failed.Repositories[0].AssigneeDir, "rev-parse", "--absolute-git-dir"))
	lease, err := agent.OpenLease(filepath.Join(gitDir, "agentic-engineering.lock"))
	if err != nil {
		t.Fatal(err)
	}
	request := workflowapi.StartRequest{IssueID: f.IssueID, Fresh: true}
	if _, err := f.Service.Start(context.Background(), request); !errors.Is(err, erp.IssueWorkspaceBusy) {
		t.Fatalf("fresh start beside a live writer: %v", err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}

	// A removed worktree cannot be leased and must not block a fresh start.
	if err := os.RemoveAll(gitDir); err != nil {
		t.Fatal(err)
	}
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseInReview)
}

func TestFreshStartRefusesADirtyCurrentCheckout(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, Policy: workmodel.Current})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
	f.Start(t)
	first := <-started
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseStopped)

	if _, err := f.Service.Start(context.Background(), workflowapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	view := f.Wait(t, workflowapi.PhaseFailed)
	if view.Error != erp.IssueWorkspaceDirty.Error() || len(f.AssigneeAdapter().Specs()) != 1 {
		t.Fatalf("error = %q, native turns = %d", view.Error, len(f.AssigneeAdapter().Specs()))
	}
	if content, err := os.ReadFile(filepath.Join(first.Workdir, "hello.txt")); err != nil || string(content) != "partial\n" {
		t.Fatalf("the Director's checkout was changed: %q %v", content, err)
	}
}

func TestRepeatedStartRequestRunsOnce(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	ctx := context.Background()
	request := workflowapi.StartRequest{IssueID: f.IssueID, RequestID: "request-1"}
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(ctx, request); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseInReview)

	// The issue has moved to In Review; the repeat still returns its result.
	repeated := func() {
		t.Helper()
		got, err := f.Service.Start(ctx, request)
		if err != nil || got.Phase != workflowapi.PhaseInReview || got.Attempt != 1 {
			t.Fatalf("repeat: %v, %s attempt %d", err, got.Phase, got.Attempt)
		}
	}
	repeated()
	f.Restart(t)
	repeated()

	for name, other := range map[string]workflowapi.StartRequest{
		"another intent": {IssueID: f.IssueID, RequestID: "request-1", Fresh: true},
		"another issue":  {IssueID: "another-issue", RequestID: "request-1"},
	} {
		if _, err := f.Service.Start(ctx, other); !errors.Is(err, erp.Conflict) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID, RequestID: strings.Repeat("x", 65)}); !errors.Is(err, erp.IssueInvalid) {
		t.Errorf("long request ID: %v", err)
	}
	if got := len(f.AssigneeAdapter().Specs()); got != 1 {
		t.Fatalf("native turns = %d, want 1", got)
	}
}
