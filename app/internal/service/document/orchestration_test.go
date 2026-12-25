package document

import (
	"context"
	"errors"
	"slices"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

func TestNothingStartsBeforeApprovalAndDependenciesAreRespected(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	plan := f.plan("# Retry")
	first, second, third := f.issue("schema", true), f.issue("api", true), f.issue("ui", true)

	if err := f.service.LinkIssue(ctx, api.IssueLink{DocumentID: plan.ID, IssueID: first}); !errors.Is(err, erp.Conflict) {
		t.Fatalf("linking before approval err = %v, want a conflict", err)
	}
	f.noStart()
	approved, err := f.service.Approve(ctx, plan.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if approved.ApprovedRevision != 1 || approved.Orchestration != models.OrchestrationRunning || approved.Shown.ApprovedBy != api.OwnerAuthor {
		t.Fatalf("approved = %+v", approved)
	}
	for _, link := range []api.IssueLink{{DocumentID: plan.ID, IssueID: first}, {DocumentID: plan.ID, IssueID: second, DependsOn: []int64{first}}, {DocumentID: plan.ID, IssueID: third}} {
		if err := f.service.LinkIssue(ctx, link); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.service.LinkIssue(ctx, api.IssueLink{DocumentID: plan.ID, IssueID: first, DependsOn: []int64{second}}); !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("a dependency cycle err = %v", err)
	}
	f.awaitStart(first)
	f.awaitStart(third)
	f.noStart()
	if got := f.executions.startedIssues(); !slices.Equal(got, []int64{first, third}) {
		t.Fatalf("independent issues started = %v, want both in parallel and not the dependent", got)
	}
	if err := f.service.MayStart(ctx, second); !errors.Is(err, erp.Conflict) {
		t.Fatalf("starting a dependent before its dependency is done err = %v", err)
	}
	f.done(first)
	f.awaitStart(second)
	f.service.IssueChanged(first)
	f.service.IssueChanged(second)
	f.noStart()
	f.executions.mu.Lock()
	defer f.executions.mu.Unlock()
	for issue, key := range f.executions.started {
		if key != StartKey(plan.UID, issue) {
			t.Fatalf("issue %d started with key %s, want the deterministic plan key", issue, key)
		}
	}
}

func TestStopEndsTheRunningExecutionsAndStartsNothingMore(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	plan := f.plan("# Retry")
	first, second := f.issue("schema", true), f.issue("api", true)
	if _, err := f.service.Approve(ctx, plan.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := f.service.LinkIssue(ctx, api.IssueLink{DocumentID: plan.ID, IssueID: first}); err != nil {
		t.Fatal(err)
	}
	if err := f.service.LinkIssue(ctx, api.IssueLink{DocumentID: plan.ID, IssueID: second, DependsOn: []int64{first}}); err != nil {
		t.Fatal(err)
	}
	f.awaitStart(first)
	stopped, err := f.service.Orchestrate(ctx, plan.ID, models.OrchestrationStopped)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.Orchestration != models.OrchestrationStopped || !slices.Equal(f.executions.stopped, []int64{first}) {
		t.Fatalf("stop = %s, stopped executions %v", stopped.Orchestration, f.executions.stopped)
	}
	if err := f.service.MayStart(ctx, first); !errors.Is(err, erp.Conflict) {
		t.Fatalf("a Lead start of a stopped plan's issue err = %v", err)
	}
	f.done(first)
	f.noStart()

	resumed, err := f.service.Orchestrate(ctx, plan.ID, models.OrchestrationRunning)
	if err != nil || resumed.Orchestration != models.OrchestrationRunning {
		t.Fatalf("resume = %+v, %v", resumed, err)
	}
	f.awaitStart(second)
	if got := f.executions.startedIssues(); !slices.Equal(got, []int64{first, second}) {
		t.Fatalf("started = %v; the stopped issue must not start again", got)
	}
}

func TestARestartKeepsThePlanAndStartsOnlyWhatIsStillReady(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	plan := f.plan("# Retry")
	first, second := f.issue("schema", true), f.issue("api", true)
	if _, err := f.service.Approve(ctx, plan.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := f.service.LinkIssue(ctx, api.IssueLink{DocumentID: plan.ID, IssueID: first}); err != nil {
		t.Fatal(err)
	}
	f.awaitStart(first)
	f.service.Close()
	// The dependent is linked while no service runs, as if the application
	// stopped before it looked at the plan.
	if err := f.store.LinkIssue(ctx, api.IssueLink{DocumentID: plan.ID, IssueID: second}); err != nil {
		t.Fatal(err)
	}
	f.service = f.open()
	f.awaitStart(second)
	f.noStart()
	reopened, err := f.service.Get(ctx, plan.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Revision != 1 || reopened.ApprovedRevision != 1 || reopened.Orchestration != models.OrchestrationRunning || len(reopened.Issues) != 2 {
		t.Fatalf("after restart = %+v", reopened)
	}
	f.executions.mu.Lock()
	defer f.executions.mu.Unlock()
	for key, launches := range f.executions.keys {
		if launches != 1 {
			t.Fatalf("key %s was sent %d times", key, launches)
		}
	}
}
