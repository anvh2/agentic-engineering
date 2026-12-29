package objective

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	api "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

func TestNothingStartsBeforeApprovalAndDependenciesAreRespected(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	draft := f.draft("Retry", 0)
	first, second, third := f.issue("schema"), f.issue("api"), f.issue("ui")
	if err := f.service.PlanIssue(ctx, api.PlanIssue{ObjectiveID: draft.ID, IssueID: first, By: byLead}); !errors.Is(err, erp.Conflict) {
		t.Fatalf("planning before approval err = %v, want a conflict", err)
	}
	if err := f.service.Group(ctx, api.Group{IssueID: first, ObjectiveID: draft.ID, By: byLead}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Approve(ctx, shown(f.get(draft.ID)), byOwner); err != nil {
		t.Fatal(err)
	}
	// Grouping authorized nothing, and neither did the approval by itself.
	f.wantStarted()

	f.plan(draft.ID, first)
	f.plan(draft.ID, second, first)
	f.plan(draft.ID, third)
	if err := f.service.PlanIssue(ctx, api.PlanIssue{ObjectiveID: draft.ID, IssueID: first, DependsOn: []int64{second}, By: byLead}); !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("a dependency cycle err = %v", err)
	}
	f.wantStarted(first, third)
	if err := f.service.MayStart(ctx, second); !errors.Is(err, erp.Conflict) {
		t.Fatalf("starting a dependent before its dependency err = %v", err)
	}
	f.review(first)
	f.wantStarted(first, third)
	f.integrated(first)
	f.wantStarted(first, second, third)
	for range 3 {
		f.service.IssueChanged(first)
		f.service.IssueChanged(second)
	}
	f.wantStarted(first, second, third)
	for _, issue := range []int64{first, second, third} {
		if key := StartKey(draft.UID, issue); !slices.Contains(f.executions.keys, key) {
			t.Errorf("issue %d was not started with its deterministic key", issue)
		}
	}
}

func TestAnIntegratedDependencyOfAnotherObjectiveWakesTheOneThatWaits(t *testing.T) {
	f := newFixture(t)
	earlier, later := f.approved("Earlier", 0), f.approved("Later", 0)
	dependency, dependent := f.issue("schema"), f.issue("api")
	f.plan(earlier.ID, dependency)
	f.plan(later.ID, dependent, dependency)
	f.wantStarted(dependency)
	f.review(dependency)
	f.wantStarted(dependency)
	f.integrated(dependency)
	f.wantStarted(dependency, dependent)
}

// Both objectives wake for the same change. The one that waits may be looked
// at first, before the look at the other finds the integration.
func TestTheObjectiveThatWaitsIsLookedAtAgainAfterAnotherFindsTheIntegration(t *testing.T) {
	f := newFixture(t)
	earlier, later := f.approved("Earlier", 0), f.approved("Later", 0)
	dependency, dependent := f.issue("schema"), f.issue("api")
	f.plan(earlier.ID, dependency)
	f.plan(later.ID, dependent, dependency)
	f.settle()
	f.review(dependency)
	f.executions.mu.Lock()
	f.executions.inBranch[dependency] = true
	f.executions.mu.Unlock()
	f.service.dispatch(later.ID)
	f.service.dispatch(earlier.ID)
	f.wantStarted(dependency, dependent)
}

func TestAStandaloneDependencyKeepsItsOwnAcceptance(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	objective := f.approved("Retry", 0)
	standalone, dependent := f.issue("loose"), f.issue("api")
	if err := f.service.MayStart(ctx, standalone); err != nil {
		t.Fatalf("an issue outside every objective err = %v", err)
	}
	if _, err := f.executions.Start(ctx, executionapi.StartRequest{IssueID: standalone, Key: "by the owner"}); err != nil {
		t.Fatal(err)
	}
	f.plan(objective.ID, dependent, standalone)
	f.review(standalone)
	f.integrated(standalone)
	f.wantStarted(standalone)
	if _, err := f.executions.Accept(models.WithActor(ctx, models.ActorHuman), standalone, ""); err != nil {
		t.Fatal(err)
	}
	f.service.IssueChanged(standalone)
	f.wantStarted(standalone, dependent)
}

func TestAStartAfterReviewPassesOnlyReviewedDependencies(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	objective := f.approved("Retry", 0)
	first, second, dependent := f.issue("schema"), f.issue("api"), f.issue("ui")
	f.plan(objective.ID, first)
	f.plan(objective.ID, second)
	f.plan(objective.ID, dependent, first, second)
	f.settle()
	f.review(first)
	if _, err := f.service.MayStartAfterReview(ctx, dependent); !errors.Is(err, erp.Conflict) {
		t.Fatalf("one dependency not reviewed err = %v, want a conflict", err)
	}
	f.review(second)
	if relied, err := f.service.MayStartAfterReview(ctx, dependent); err != nil || !slices.Equal(relied, []string{"AEP-1", "AEP-2"}) {
		t.Fatalf("both reviewed: relied = %v, err = %v", relied, err)
	}
	if err := f.service.MayStart(ctx, dependent); !errors.Is(err, erp.Conflict) {
		t.Fatalf("a plain start still waits for the integration, err = %v", err)
	}
	if _, err := f.service.MayStartAfterReview(ctx, f.issue("loose")); !errors.Is(err, erp.Conflict) {
		t.Fatalf("an issue outside every objective err = %v, want a conflict", err)
	}
	if _, err := f.service.Orchestrate(ctx, objective.ID, models.OrchestrationPaused, byLead); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.MayStartAfterReview(ctx, dependent); !errors.Is(err, erp.Conflict) {
		t.Fatalf("a paused objective err = %v, want a conflict", err)
	}
}

func TestStopEndsTheRunningExecutionsOfItsObjectiveOnly(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	objective, other := f.approved("Retry", 0), f.approved("Other", 0)
	first, second, unrelated := f.issue("schema"), f.issue("api"), f.issue("elsewhere")
	f.plan(objective.ID, first)
	f.plan(objective.ID, second, first)
	f.plan(other.ID, unrelated)
	f.wantStarted(first, unrelated)
	stopped, err := f.service.Orchestrate(ctx, objective.ID, models.OrchestrationStopped, byOwner)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.Orchestration != models.OrchestrationStopped || !slices.Equal(f.executions.stopped, []int64{first}) || f.get(other.ID).Orchestration != models.OrchestrationRunning {
		t.Fatalf("stop = %s, stopped executions %v", stopped.Orchestration, f.executions.stopped)
	}
	if err := f.service.MayStart(ctx, first); !errors.Is(err, erp.Conflict) {
		t.Fatalf("a Lead start in a stopped objective err = %v", err)
	}
	// The Owner halted it, so an agent does not resume it.
	if _, err := f.service.Orchestrate(ctx, objective.ID, models.OrchestrationRunning, byLead); !errors.Is(err, erp.Conflict) {
		t.Fatalf("an agent resumed what the Owner stopped: %v", err)
	}
	if _, err := f.service.Orchestrate(ctx, objective.ID, models.OrchestrationRunning, byOwner); err != nil {
		t.Fatal(err)
	}
	// What a person stopped waits for a person.
	f.wantStarted(first, unrelated)
}

func TestAnAgentResumesWhatAnAgentPaused(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	objective := f.approved("Retry", 0)
	if _, err := f.service.Orchestrate(ctx, objective.ID, models.OrchestrationPaused, byLead); err != nil {
		t.Fatal(err)
	}
	issue := f.issue("schema")
	f.plan(objective.ID, issue)
	f.wantStarted()
	if _, err := f.service.Orchestrate(ctx, objective.ID, models.OrchestrationRunning, byLead); err != nil {
		t.Fatal(err)
	}
	f.wantStarted(issue)
	if _, err := f.service.Orchestrate(ctx, objective.ID, models.OrchestrationIdle, byOwner); !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("setting a state only acceptance sets: %v", err)
	}
	draft := f.draft("Draft", 0)
	if _, err := f.service.Orchestrate(ctx, draft.ID, models.OrchestrationRunning, byOwner); !errors.Is(err, erp.Conflict) {
		t.Fatalf("a draft ran: %v", err)
	}
}

func TestARestartResumesInterruptedWorkOnceAndStartsWhatBecameReady(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	objective := f.approved("Retry", 0)
	first, second := f.issue("schema"), f.issue("api")
	f.plan(objective.ID, first)
	f.wantStarted(first)
	f.service.Close()
	// The application ended with work running, and an issue was planned that
	// the worker never looked at.
	before, err := f.executions.save(ctx, first, models.ExecutionPhaseInterrupted, func(*models.ExecutionMetadata) {})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.PlanIssue(ctx, api.PlanIssue{ObjectiveID: objective.ID, IssueID: second, By: byLead}); err != nil {
		t.Fatal(err)
	}
	f.open()
	f.wantStarted(first, first, second)
	after, err := f.executions.Get(ctx, first)
	if err != nil || after.ID != before.ID || after.Attempt != 2 || !after.Active {
		t.Fatalf("resumed = %+v, %v; want attempt 2 of execution %d", after.Execution, err, before.ID)
	}
	f.service.Close()
	f.open()
	f.wantStarted(first, first, second)
}

func TestWhenAnInterruptedExecutionGoesOn(t *testing.T) {
	at := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)
	stopped := func(cause models.ExecutionCause, attempt int, uncounted ...int) executionapi.Execution {
		row := models.Execution{
			ID:        1,
			Phase:     models.ExecutionPhaseStopped,
			Metadata:  models.ExecutionMetadata{Cause: cause, UncountedAttemptNumbers: uncounted},
			CreatedAt: at.Add(-time.Hour),
			UpdatedAt: at,
		}
		if cause == models.ExecutionCauseProviderLimit || cause == models.ExecutionCauseProviderError || cause == "" {
			row.Phase = models.ExecutionPhaseFailed
		}
		return executionapi.Execution{Execution: row, Attempt: attempt}
	}
	imported := api.Objective{Events: []models.ObjectiveEvent{{Kind: models.ObjectiveEventKindImported, CreatedAt: at}}}
	for _, tt := range []struct {
		name      string
		objective api.Objective
		execution executionapi.Execution
		resumes   bool
		after     time.Duration
	}{
		{name: "never started"},
		{name: "running", execution: executionapi.Execution{Execution: models.Execution{ID: 1, Phase: models.ExecutionPhaseRunning}, Active: true}},
		{name: "application shutdown", execution: stopped(models.ExecutionCauseShutdown, 1), resumes: true},
		{name: "first provider limit", execution: stopped(models.ExecutionCauseProviderLimit, 1, 1), resumes: true, after: 15 * time.Minute},
		{name: "third provider limit in a row", execution: stopped(models.ExecutionCauseProviderLimit, 4, 2, 3, 4), resumes: true, after: time.Hour},
		{name: "a limit after counted work", execution: stopped(models.ExecutionCauseProviderLimit, 4, 1, 4), resumes: true, after: 15 * time.Minute},
		{name: "sixth provider error", execution: stopped(models.ExecutionCauseProviderError, 6, 1, 2, 3, 4, 5, 6), resumes: true, after: 4 * time.Hour},
		{name: "too many provider errors", execution: stopped(models.ExecutionCauseProviderError, 7, 1, 2, 3, 4, 5, 6, 7)},
		{name: "stopped by the Owner", execution: stopped(models.ExecutionCauseOwnerStop, 1, 1)},
		{name: "failed by its agents", execution: stopped("", 1)},
		{name: "escalated", execution: stopped(models.ExecutionCauseEscalation, 1)},
		{name: "over budget", execution: stopped(models.ExecutionCauseBudget, 1)},
		{name: "from before the import", objective: imported, execution: stopped(models.ExecutionCauseShutdown, 1)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			due, resumes := resumeAt(tt.objective, tt.execution)
			if resumes != tt.resumes {
				t.Fatalf("resumes = %v, want %v", resumes, tt.resumes)
			}
			if resumes && !due.Equal(at.Add(tt.after)) {
				t.Fatalf("due after %s, want %s", due.Sub(at), tt.after)
			}
		})
	}
}

func TestAProviderLimitWaitsWithoutABusyRetry(t *testing.T) {
	f := newFixture(t)
	objective := f.approved("Retry", f.conversation(f.lead))
	issue := f.issue("schema")
	f.plan(objective.ID, issue)
	f.wantStarted(issue)
	f.work(issue, models.ExecutionPhaseFailed, func(metadata *models.ExecutionMetadata) {
		metadata.Cause, metadata.UncountedAttemptNumbers, metadata.ReviewRounds = models.ExecutionCauseProviderLimit, []int{1}, 1
	})
	for range 3 {
		f.service.IssueChanged(issue)
	}
	f.wantStarted(issue)
	stored, err := f.executions.Get(context.Background(), issue)
	if err != nil || stored.Metadata.ReviewRounds != 1 || stored.Attempt != 1 {
		t.Fatalf("the interruption changed the execution: %+v, %v", stored.Execution, err)
	}
	// Antra goes on by itself, so the Lead is not asked.
	if notes := f.followUp(objective.ID).Notes; len(notes) != 0 {
		t.Fatalf("notes = %+v, want none", notes)
	}
}
