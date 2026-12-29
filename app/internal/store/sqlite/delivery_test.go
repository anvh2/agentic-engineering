package sqlite

import (
	"context"
	"errors"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/delivery"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type deliveryFixture struct {
	t         *testing.T
	db        *Store
	ctx       context.Context
	project   int64
	issue     int64
	execution models.Execution
	repos     []models.Repository
}

func newDeliveryFixture(t *testing.T) *deliveryFixture {
	t.Helper()
	ctx := context.Background()
	db := openProjectStore(t)
	project, err := db.SaveProject(ctx, projectapi.Project{
		Project:      models.Project{Name: "Fixture", Key: "DLV", DeliveryPolicy: models.DeliveryPolicyKeepIsolated},
		Repositories: []models.Repository{{Name: "lib", LocalPath: "/work/lib"}, {Name: "api", LocalPath: "/work/api"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := db.Project(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	started := startExecution(t, db, project, false)
	f := &deliveryFixture{t: t, db: db, ctx: ctx, project: project, issue: started.Issue, execution: started.Execution, repos: saved.Repositories}
	f.save(models.ExecutionPhaseRunning)
	f.save(models.ExecutionPhaseInReview)
	return f
}

func (f *deliveryFixture) save(phase models.ExecutionPhase) {
	f.t.Helper()
	f.execution.Phase = phase
	saved, _, err := f.db.SaveExecution(f.ctx, f.execution, models.ExecutionAttempt{Number: 1})
	if err != nil {
		f.t.Fatal(err)
	}
	f.execution = saved
}

func (f *deliveryFixture) attemptID() int64 {
	f.t.Helper()
	attempts, err := f.db.Attempts(f.ctx, f.execution.ID)
	if err != nil || len(attempts) == 0 {
		f.t.Fatalf("attempts = %+v, %v", attempts, err)
	}
	return attempts[len(attempts)-1].ID
}

func (f *deliveryFixture) plan(policy models.DeliveryPolicy) api.Delivery {
	f.t.Helper()
	plan := api.Delivery{Delivery: models.Delivery{AttemptID: f.attemptID(), Policy: policy, PlanRevision: "rev-" + string(policy), Subject: "DLV-1: fixture"}}
	for _, repository := range f.repos {
		plan.Repositories = append(plan.Repositories, models.DeliveryRepository{
			RepositoryID:   repository.ID,
			Path:           repository.LocalPath,
			BaseCommit:     "b-" + repository.Name,
			SnapshotCommit: "s-" + repository.Name,
			PatchChecksum:  "p-" + repository.Name,
			TargetBranch:   "main",
			DeliveryBranch: "delivery/" + repository.Name,
		})
	}
	return plan
}

func (f *deliveryFixture) accept(plan api.Delivery) api.Delivery {
	f.t.Helper()
	if err := f.db.SaveDeliveryPlan(f.ctx, plan); err != nil {
		f.t.Fatal(err)
	}
	f.save(models.ExecutionPhaseAccepted)
	stored, err := f.db.IssueDelivery(f.ctx, f.issue, 0)
	if err != nil {
		f.t.Fatal(err)
	}
	return stored
}

func (f *deliveryFixture) issueStatus() models.IssueStatus {
	f.t.Helper()
	issue, err := f.db.Issue(f.ctx, f.issue)
	if err != nil {
		f.t.Fatal(err)
	}
	return issue.Status
}

func (f *deliveryFixture) change(id int64, from, to models.DeliveryRepositoryStatus, recovery *models.DeliveryRecovery) (models.DeliveryRepository, error) {
	return f.db.ChangeRepository(f.ctx, api.Change{
		ID: id, From: from, To: to, Recovery: recovery,
		Event: &models.DeliveryEvent{Kind: models.DeliveryEventKindCommitted, Actor: models.ActorRuntime, Summary: string(from) + " to " + string(to)},
	})
}

func (f *deliveryFixture) delivery(id int64) api.Delivery {
	f.t.Helper()
	delivery, err := f.db.Delivery(f.ctx, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return delivery
}

func TestKeepIsolatedCompletesAtAcceptanceAndMarksTheIssueDone(t *testing.T) {
	f := newDeliveryFixture(t)
	if err := f.db.SaveDeliveryPlan(f.ctx, f.plan(models.DeliveryPolicyKeepIsolated)); err != nil {
		t.Fatal(err)
	}
	if got := f.issueStatus(); got != models.IssueStatusInReview {
		t.Fatalf("a stored plan must not change the issue: %s", got)
	}
	f.save(models.ExecutionPhaseAccepted)
	stored, err := f.db.IssueDelivery(f.ctx, f.issue, 0)
	if err != nil || stored.Status != models.DeliveryStatusCompleted || stored.CompletedAt == nil {
		t.Fatalf("delivery = %+v, %v", stored, err)
	}
	for _, repository := range stored.Repositories {
		if repository.Status != models.DeliveryRepositoryStatusCompleted || repository.CompletedAt == nil {
			t.Fatalf("repository %s = %+v", repository.Path, repository)
		}
	}
	if got := f.issueStatus(); got != models.IssueStatusDone {
		t.Fatalf("issue = %s, want DONE", got)
	}
	events, err := f.db.DeliveryEvents(f.ctx, stored.ID, 10)
	if err != nil || len(events) != 1 || events[0].Kind != models.DeliveryEventKindAccepted {
		t.Fatalf("events = %+v, %v", events, err)
	}
}

func TestAcceptanceWithoutADeliveryStillMarksTheIssueDone(t *testing.T) {
	f := newDeliveryFixture(t)
	f.save(models.ExecutionPhaseAccepted)
	if got := f.issueStatus(); got != models.IssueStatusDone {
		t.Fatalf("issue = %s, want DONE", got)
	}
	if _, err := f.db.IssueDelivery(f.ctx, f.issue, 0); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("no delivery was planned: %v", err)
	}
}

func TestIssueBecomesDoneOnlyWhenEveryRepositoryCompletes(t *testing.T) {
	f := newDeliveryFixture(t)
	stored := f.accept(f.plan(models.DeliveryPolicyLocalCommits))
	if stored.Status != models.DeliveryStatusPending || f.issueStatus() != models.IssueStatusInReview {
		t.Fatalf("accepted with a pending delivery: delivery %s, issue %s", stored.Status, f.issueStatus())
	}
	first, second := stored.Repositories[0], stored.Repositories[1]
	if _, err := f.change(first.ID, models.DeliveryRepositoryStatusPending, models.DeliveryRepositoryStatusRunning, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.delivery(stored.ID).Status; got != models.DeliveryStatusRunning {
		t.Fatalf("a running repository = %s", got)
	}
	if _, err := f.change(first.ID, models.DeliveryRepositoryStatusRunning, models.DeliveryRepositoryStatusCompleted, nil); err != nil {
		t.Fatal(err)
	}
	if mid := f.delivery(stored.ID); mid.Status != models.DeliveryStatusRunning || f.issueStatus() != models.IssueStatusInReview {
		t.Fatalf("one repository done: delivery %s, issue %s", mid.Status, f.issueStatus())
	}
	recovery := &models.DeliveryRecovery{Class: models.RecoveryClassRetryable, FailureReason: "disk full"}
	if _, err := f.change(second.ID, models.DeliveryRepositoryStatusPending, models.DeliveryRepositoryStatusFailed, recovery); err != nil {
		t.Fatal(err)
	}
	failed := f.delivery(stored.ID)
	if failed.Status != models.DeliveryStatusPartialSuccess || f.issueStatus() != models.IssueStatusInReview {
		t.Fatalf("partial success must keep the issue open: delivery %s, issue %s", failed.Status, f.issueStatus())
	}
	if completed := failed.Repositories[0]; completed.Status != models.DeliveryRepositoryStatusCompleted {
		t.Fatalf("a completed repository was not preserved: %+v", completed)
	}
	if got := failed.Repositories[1].Metadata.Recovery; got == nil || got.Class != models.RecoveryClassRetryable || got.FailureReason != "disk full" {
		t.Fatalf("recovery = %+v", got)
	}
	for _, step := range [][2]models.DeliveryRepositoryStatus{
		{models.DeliveryRepositoryStatusFailed, models.DeliveryRepositoryStatusPending},
		{models.DeliveryRepositoryStatusPending, models.DeliveryRepositoryStatusRunning},
		{models.DeliveryRepositoryStatusRunning, models.DeliveryRepositoryStatusCompleted},
	} {
		if _, err := f.change(second.ID, step[0], step[1], nil); err != nil {
			t.Fatal(err)
		}
	}
	done := f.delivery(stored.ID)
	if done.Status != models.DeliveryStatusCompleted || done.CompletedAt == nil {
		t.Fatalf("delivery = %+v", done)
	}
	if got := f.issueStatus(); got != models.IssueStatusDone {
		t.Fatalf("issue = %s, want DONE once the policy is satisfied", got)
	}
}

func TestChangeRepositoryEnforcesTheTransitionTableAndExpectedState(t *testing.T) {
	f := newDeliveryFixture(t)
	stored := f.accept(f.plan(models.DeliveryPolicyPullRequests))
	id := stored.Repositories[0].ID
	if _, err := f.change(id, models.DeliveryRepositoryStatusPending, models.DeliveryRepositoryStatusBlocked, nil); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		id   int64
		from models.DeliveryRepositoryStatus
		to   models.DeliveryRepositoryStatus
		want error
	}{
		{"blocked work cannot complete without being retried", id, models.DeliveryRepositoryStatusBlocked, models.DeliveryRepositoryStatusCompleted, store.ErrStale},
		{"stale expectation", id, models.DeliveryRepositoryStatusRunning, models.DeliveryRepositoryStatusCompleted, store.ErrStale},
		{"unknown repository", 9999, models.DeliveryRepositoryStatusPending, models.DeliveryRepositoryStatusRunning, store.ErrMissing},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := f.change(test.id, test.from, test.to, nil); !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
		})
	}
	unchanged := f.delivery(stored.ID)
	if unchanged.Repositories[0].Status != models.DeliveryRepositoryStatusBlocked {
		t.Fatalf("a refused change altered the repository: %+v", unchanged)
	}
	events, err := f.db.DeliveryEvents(f.ctx, stored.ID, 10)
	if err != nil || len(events) != 2 {
		t.Fatalf("a refused change left an event: %+v, %v", events, err)
	}
}

func TestRetriesAreBoundToTheRepositoryVersion(t *testing.T) {
	f := newDeliveryFixture(t)
	stored := f.accept(f.plan(models.DeliveryPolicyPullRequests))
	repository := stored.Repositories[0]
	failure := &models.DeliveryRecovery{Class: models.RecoveryClassRetryable, FailureReason: "remote refused"}
	failed, err := f.change(repository.ID, models.DeliveryRepositoryStatusPending, models.DeliveryRepositoryStatusFailed, failure)
	if err != nil || failed.Version != repository.Version+1 {
		t.Fatalf("failed = %+v, %v", failed, err)
	}
	stale := repository.Version
	_, err = f.db.ChangeRepository(f.ctx, api.Change{
		ID: repository.ID, From: models.DeliveryRepositoryStatusFailed, To: models.DeliveryRepositoryStatusPending, ExpectedVersion: &stale,
	})
	if !errors.Is(err, store.ErrStale) {
		t.Fatalf("a retry on a stale version = %v", err)
	}
	current := failed.Version
	retried, err := f.db.ChangeRepository(f.ctx, api.Change{
		ID: repository.ID, From: models.DeliveryRepositoryStatusFailed, To: models.DeliveryRepositoryStatusPending, ExpectedVersion: &current,
		Event: &models.DeliveryEvent{Kind: models.DeliveryEventKindRetryRequested, Actor: models.ActorHuman, Summary: "Retry requested."},
	})
	if err != nil || retried.Status != models.DeliveryRepositoryStatusPending || retried.Version != current+1 {
		t.Fatalf("retried = %+v, %v", retried, err)
	}
	if retried.Metadata.Recovery == nil || retried.Metadata.Recovery.FailureReason != "remote refused" {
		t.Fatalf("a retry dropped the recovery context: %+v", retried.Metadata.Recovery)
	}
}

func TestPlannedDeliveriesAreInertUntilAcceptance(t *testing.T) {
	f := newDeliveryFixture(t)
	plan := f.plan(models.DeliveryPolicyLocalCommits)
	if err := f.db.SaveDeliveryPlan(f.ctx, plan); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.IssueDelivery(f.ctx, f.issue, 0); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("a PLANNED delivery is visible as the issue's delivery: %v", err)
	}
	if open, err := f.db.OpenDeliveries(f.ctx); err != nil || len(open) != 0 {
		t.Fatalf("a PLANNED delivery is open work: %+v, %v", open, err)
	}
	replanned := f.plan(models.DeliveryPolicyExportPatches)
	if err := f.db.SaveDeliveryPlan(f.ctx, replanned); err != nil {
		t.Fatalf("a PLANNED delivery must be replaceable: %v", err)
	}
	f.save(models.ExecutionPhaseAccepted)
	stored, err := f.db.IssueDelivery(f.ctx, f.issue, 0)
	if err != nil || stored.Policy != models.DeliveryPolicyExportPatches || len(stored.Repositories) != 2 {
		t.Fatalf("delivery = %+v, %v", stored, err)
	}
	if _, err := f.change(stored.Repositories[0].ID, models.DeliveryRepositoryStatusPending, models.DeliveryRepositoryStatusRunning, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SaveDeliveryPlan(f.ctx, replanned); !errors.Is(err, store.ErrStale) {
		t.Fatalf("an accepted delivery was replanned: %v", err)
	}
	missing := plan
	missing.AttemptID = 9999
	if err := f.db.SaveDeliveryPlan(f.ctx, missing); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("a plan for an unknown attempt = %v", err)
	}
}

func TestOperationsAreIdempotentAndKeepTheirFirstIntent(t *testing.T) {
	f := newDeliveryFixture(t)
	stored := f.accept(f.plan(models.DeliveryPolicyPullRequests))
	id := stored.Repositories[0].ID
	first, err := f.db.StartOperation(f.ctx, id, models.DeliveryOperationKindCommit, models.DeliveryOperationData{Message: "first", Branch: "delivery/lib"})
	if err != nil || first.Resumed || first.Attempts != 1 || first.Status != models.DeliveryOperationStatusPending {
		t.Fatalf("first = %+v, %v", first, err)
	}
	pending, err := f.db.PendingOperations(f.ctx)
	if err != nil || len(pending) != 1 || pending[0].DeliveryRepositoryID != id || pending[0].DeliveryID != stored.ID || pending[0].Kind != models.DeliveryOperationKindCommit {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	again, err := f.db.StartOperation(f.ctx, id, models.DeliveryOperationKindCommit, models.DeliveryOperationData{Message: "second"})
	if err != nil || !again.Resumed || again.Attempts != 2 || again.Intent.Message != "first" {
		t.Fatalf("a restarted operation must keep its first intent: %+v, %v", again, err)
	}
	if err := f.db.FinishOperation(f.ctx, id, models.DeliveryOperationKindCommit, models.DeliveryOperationStatusSucceeded, &models.DeliveryOperationData{Commit: "c1"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishOperation(f.ctx, id, models.DeliveryOperationKindCommit, models.DeliveryOperationStatusSucceeded, &models.DeliveryOperationData{Commit: "c1"}, ""); err != nil {
		t.Fatalf("finishing twice must be a no-op: %v", err)
	}
	if err := f.db.FinishOperation(f.ctx, id, models.DeliveryOperationKindCommit, models.DeliveryOperationStatusFailed, nil, "late"); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a settled operation was rewritten: %v", err)
	}
	done, err := f.db.StartOperation(f.ctx, id, models.DeliveryOperationKindCommit, models.DeliveryOperationData{Message: "third"})
	if err != nil || done.Status != models.DeliveryOperationStatusSucceeded || done.Result == nil || done.Result.Commit != "c1" || done.Attempts != 2 {
		t.Fatalf("a succeeded operation must not run again: %+v, %v", done, err)
	}
	if pending, err := f.db.PendingOperations(f.ctx); err != nil || len(pending) != 0 {
		t.Fatalf("pending after success = %+v, %v", pending, err)
	}
	if err := f.db.FinishOperation(f.ctx, id, models.DeliveryOperationKindPush, models.DeliveryOperationStatusSucceeded, nil, ""); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("finishing an operation that never started = %v", err)
	}
	if _, err := f.db.StartOperation(f.ctx, 9999, models.DeliveryOperationKindPush, models.DeliveryOperationData{}); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("starting on an unknown repository = %v", err)
	}
	reloaded := f.delivery(stored.ID).Repositories[0]
	if reloaded.Metadata.Operations[models.DeliveryOperationKindCommit].Result.Commit != "c1" {
		t.Fatalf("the ledger was not stored on the repository: %+v", reloaded.Metadata)
	}
}

func TestHistoryAndProjectQueries(t *testing.T) {
	f := newDeliveryFixture(t)
	stored := f.accept(f.plan(models.DeliveryPolicyLocalCommits))
	if _, err := f.change(stored.Repositories[0].ID, models.DeliveryRepositoryStatusPending, models.DeliveryRepositoryStatusRunning, nil); err != nil {
		t.Fatal(err)
	}
	events, err := f.db.DeliveryEvents(f.ctx, stored.ID, 10)
	if err != nil || len(events) != 2 || events[0].Kind != models.DeliveryEventKindAccepted || events[1].RepositoryPath != stored.Repositories[0].Path {
		t.Fatalf("events = %+v, %v", events, err)
	}
	if latest, err := f.db.DeliveryEvents(f.ctx, stored.ID, 1); err != nil || len(latest) != 1 || latest[0].ID != events[1].ID {
		t.Fatalf("the limit must keep the newest events: %+v, %v", latest, err)
	}
	byProject, err := f.db.ProjectDeliveries(f.ctx, f.project)
	if err != nil || len(byProject) != 1 || byProject[0].ID != stored.ID || byProject[0].IssueID != f.issue || byProject[0].AttemptNumber != 1 {
		t.Fatalf("project deliveries = %+v, %v", byProject, err)
	}
	if other, err := f.db.ProjectDeliveries(f.ctx, f.project+100); err != nil || len(other) != 0 {
		t.Fatalf("another project's deliveries = %+v, %v", other, err)
	}
	if open, err := f.db.OpenDeliveries(f.ctx); err != nil || len(open) != 1 {
		t.Fatalf("open deliveries = %+v, %v", open, err)
	}
	if history, err := f.db.IssueDeliveries(f.ctx, f.issue, 1, 10); err != nil || len(history) != 0 {
		t.Fatalf("deliveries before the first attempt = %+v, %v", history, err)
	}
	if history, err := f.db.IssueDeliveries(f.ctx, f.issue, 0, 10); err != nil || len(history) != 1 {
		t.Fatalf("issue deliveries = %+v, %v", history, err)
	}
	if _, err := f.db.Delivery(f.ctx, 9999); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("an unknown delivery = %v", err)
	}
}

// P-05: an accepted change whose delivery has not completed keeps its
// repositories linked, because a retry of the delivery checks the link.
func TestUnlinkingARepositoryWaitsForItsUnfinishedDelivery(t *testing.T) {
	f := newDeliveryFixture(t)
	stored := f.accept(f.plan(models.DeliveryPolicyLocalCommits))
	project, err := f.db.Project(f.ctx, f.project)
	if err != nil {
		t.Fatal(err)
	}
	project.Repositories = project.Repositories[:1]
	var inUse store.RepositoryInUseError
	if _, err := f.db.SaveProject(f.ctx, project); !errors.As(err, &inUse) || len(inUse.Issues) != 1 || inUse.Issues[0] != "DLV-1" {
		t.Fatalf("unlink during a pending delivery error = %v", err)
	}
	for _, repository := range stored.Repositories {
		for _, step := range [][2]models.DeliveryRepositoryStatus{
			{models.DeliveryRepositoryStatusPending, models.DeliveryRepositoryStatusRunning},
			{models.DeliveryRepositoryStatusRunning, models.DeliveryRepositoryStatusCompleted},
		} {
			if _, err := f.change(repository.ID, step[0], step[1], nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := f.db.SaveProject(f.ctx, project); err != nil {
		t.Fatalf("unlink after the delivery completed error = %v", err)
	}
}
