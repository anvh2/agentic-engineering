package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	issueUID     = "00000000-0000-4000-8000-0000000000a1"
	executionUID = "00000000-0000-4000-8000-0000000000b1"
)

func text(value string) *string { return &value }

type deliveryFixture struct {
	t   *testing.T
	db  *Store
	ctx context.Context
}

func newDeliveryFixture(t *testing.T) *deliveryFixture {
	t.Helper()
	ctx := context.Background()
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "delivery.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	project := projectapi.Project{
		ID:   "project-1",
		Name: "Fixture",
		Repositories: []projectapi.Repository{
			{ID: "lib", Name: "lib", Path: "/work/lib"},
			{ID: "api", Name: "api", Path: "/work/api"},
		},
	}
	if err := db.SaveWorkingProjects(ctx, []projectapi.Project{project}); err != nil {
		t.Fatal(err)
	}
	issue := workapi.Issue{
		ID:              issueUID,
		IssueKey:        "DLV",
		Project:         project.ID,
		Title:           "Fixture",
		Status:          workmodel.Todo,
		Priority:        workmodel.NoPriority,
		WorkspacePolicy: workmodel.Isolated,
		CommitPolicy:    workmodel.NoCommits,
	}
	if err := db.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	f := &deliveryFixture{t: t, db: db, ctx: ctx}
	f.checkpoint("PREPARING", 1)
	f.checkpoint("IN_REVIEW", 1)
	return f
}

// checkpoint saves the execution at the given phase, following its version.
func (f *deliveryFixture) checkpoint(phase string, attempt int) {
	f.t.Helper()
	saved, err := f.db.LoadExecutions(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	cp := store.ExecutionCheckpoint{
		UID:      executionUID,
		IssueUID: issueUID,
		Phase:    phase,
		Attempt:  attempt,
		Data:     []byte("{}"),
	}
	if len(saved) == 1 {
		cp.Version = saved[0].Version
	}
	if err := f.db.SaveExecution(f.ctx, cp); err != nil {
		f.t.Fatal(err)
	}
}

func (f *deliveryFixture) plan(policy delivery.Policy, attempt int) deliveryapi.Group {
	f.t.Helper()
	changed := []delivery.PlanRepository{
		{
			ID:             "lib",
			Name:           "lib",
			Path:           "/work/lib",
			BaseCommit:     "b1",
			SnapshotCommit: "s1",
			PatchSHA256:    "p1",
			TargetBranch:   "main",
			DeliveryBranch: "delivery/lib",
		},
		{
			ID:             "api",
			Name:           "api",
			Path:           "/work/api",
			BaseCommit:     "b2",
			SnapshotCommit: "s2",
			PatchSHA256:    "p2",
			TargetBranch:   "main",
			DeliveryBranch: "delivery/api",
		},
	}
	plan, err := delivery.BuildPlan(policy, "DLV-01: fixture", changed, []string{"lib", "api"})
	if err != nil {
		f.t.Fatal(err)
	}
	group := deliveryapi.Group{
		UID:                 fmt.Sprintf("group-%d-%s", attempt, policy),
		Attempt:             attempt,
		Policy:              policy,
		PlanRevision:        plan.Revision,
		Plan:                plan,
		RemoteAuthorization: delivery.RemoteNone,
	}
	if policy.Remote() {
		group.RemoteAuthorization = delivery.RemotePushAndDraftPR
	}
	for _, repository := range plan.Repositories {
		repositoryDelivery := deliveryapi.RepositoryDelivery{
			UID:            "repo-" + repository.ID + "-" + group.UID,
			RepositoryID:   repository.ID,
			Path:           repository.Path,
			BaseCommit:     repository.BaseCommit,
			SnapshotCommit: repository.SnapshotCommit,
			PatchSHA256:    repository.PatchSHA256,
			TargetBranch:   repository.TargetBranch,
			DeliveryBranch: repository.DeliveryBranch,
		}
		group.Repositories = append(group.Repositories, repositoryDelivery)
	}
	return group
}

func (f *deliveryFixture) accept(group deliveryapi.Group) deliveryapi.Group {
	f.t.Helper()
	if err := f.db.SaveDeliveryPlan(f.ctx, issueUID, group.Attempt, group); err != nil {
		f.t.Fatal(err)
	}
	f.checkpoint("ACCEPTED", group.Attempt)
	stored, err := f.db.DeliveryGroup(f.ctx, group.UID)
	if err != nil {
		f.t.Fatal(err)
	}
	return stored
}

func (f *deliveryFixture) issueStatus() workmodel.Status {
	f.t.Helper()
	issue, err := f.db.WorkingIssue(f.ctx, issueUID)
	if err != nil {
		f.t.Fatal(err)
	}
	return issue.Status
}

func (f *deliveryFixture) change(uid string, from, to delivery.RepositoryStatus, set store.Fields) (deliveryapi.RepositoryDelivery, error) {
	change := store.Change{
		UID:  uid,
		From: from,
		To:   to,
		Set:  set,
		Event: deliveryapi.Event{
			Kind:    "TEST",
			Actor:   delivery.ActorRuntime,
			Summary: string(from) + " to " + string(to),
		},
	}
	return f.db.ChangeRepository(f.ctx, change)
}

func TestKeepIsolatedCompletesAtAcceptanceAndMarksTheIssueDone(t *testing.T) {
	f := newDeliveryFixture(t)
	group := f.plan(delivery.KeepIsolated, 1)
	if err := f.db.SaveDeliveryPlan(f.ctx, issueUID, 1, group); err != nil {
		t.Fatal(err)
	}
	if got := f.issueStatus(); got != workmodel.InReview {
		t.Fatalf("a stored plan must not change the issue: %s", got)
	}
	stored := f.accept(group)
	if stored.Status != delivery.GroupCompleted || stored.AcceptedAt == "" || stored.CompletedAt == "" {
		t.Fatalf("group = %+v", stored)
	}
	for _, repository := range stored.Repositories {
		if repository.Status != delivery.Completed || repository.CompletedAt == "" {
			t.Fatalf("repository %s = %+v", repository.Path, repository)
		}
	}
	if got := f.issueStatus(); got != workmodel.Done {
		t.Fatalf("issue = %s, want DONE", got)
	}
	events, err := f.db.DeliveryEvents(f.ctx, group.UID, 10)
	if err != nil || len(events) != 1 || events[0].Kind != "ACCEPTED" || events[0].Seq != 1 {
		t.Fatalf("events = %+v, %v", events, err)
	}
}

func TestIssueBecomesDoneOnlyWhenEveryRepositoryCompletes(t *testing.T) {
	f := newDeliveryFixture(t)
	group := f.accept(f.plan(delivery.LocalCommits, 1))
	if group.Status != delivery.GroupPending || f.issueStatus() != workmodel.InReview {
		t.Fatalf("accepted with a pending delivery: group %s, issue %s", group.Status, f.issueStatus())
	}
	first, second := group.Repositories[0], group.Repositories[1]
	if _, err := f.change(first.UID, delivery.Pending, delivery.Committing, store.Fields{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.change(first.UID, delivery.Committing, delivery.Completed, store.Fields{DeliveryCommit: text("c1")}); err != nil {
		t.Fatal(err)
	}
	mid, err := f.db.DeliveryGroup(f.ctx, group.UID)
	if err != nil {
		t.Fatal(err)
	}
	if mid.Status != delivery.Running || f.issueStatus() != workmodel.InReview {
		t.Fatalf("one repository done: group %s, issue %s", mid.Status, f.issueStatus())
	}
	if _, err := f.change(second.UID, delivery.Pending, delivery.Failed, store.Fields{
		Recovery: &deliveryapi.Recovery{Class: delivery.RecoveryRetryable, Reason: "disk full"},
	}); err != nil {
		t.Fatal(err)
	}
	failed, err := f.db.DeliveryGroup(f.ctx, group.UID)
	if err != nil {
		t.Fatal(err)
	}
	if failed.Status != delivery.PartialSuccess || f.issueStatus() != workmodel.InReview {
		t.Fatalf("partial success must keep the issue open: group %s, issue %s", failed.Status, f.issueStatus())
	}
	if completed := failed.Repositories[0]; completed.DeliveryCommit != "c1" {
		t.Fatalf("a completed delivery was not preserved: %+v", completed)
	}
	for _, step := range [][2]delivery.RepositoryStatus{{delivery.Failed, delivery.Pending}, {delivery.Pending, delivery.Committing}, {delivery.Committing, delivery.Completed}} {
		if _, err := f.change(second.UID, step[0], step[1], store.Fields{}); err != nil {
			t.Fatal(err)
		}
	}
	done, err := f.db.DeliveryGroup(f.ctx, group.UID)
	if err != nil || done.Status != delivery.GroupCompleted || done.CompletedAt == "" {
		t.Fatalf("group = %+v, %v", done, err)
	}
	if got := f.issueStatus(); got != workmodel.Done {
		t.Fatalf("issue = %s, want DONE once the policy is satisfied", got)
	}
}

func TestChangeRepositoryEnforcesTheTransitionTableAndExpectedState(t *testing.T) {
	f := newDeliveryFixture(t)
	group := f.accept(f.plan(delivery.PullRequests, 1))
	uid := group.Repositories[0].UID
	tests := []struct {
		name string
		from delivery.RepositoryStatus
		to   delivery.RepositoryStatus
		uid  string
		want error
	}{
		{
			name: "push without a commit",
			from: delivery.Pending,
			to:   delivery.Pushing,
			uid:  uid,
			want: delivery.ErrTransition,
		},
		{
			name: "stale expectation",
			from: delivery.Pushing,
			to:   delivery.Completed,
			uid:  uid,
			want: store.ErrStale,
		},
		{
			name: "unknown repository",
			from: delivery.Pending,
			to:   delivery.Committing,
			uid:  "missing",
			want: store.ErrMissing,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := f.change(test.uid, test.from, test.to, store.Fields{}); !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
		})
	}
	unchanged, err := f.db.DeliveryGroup(f.ctx, group.UID)
	if err != nil || unchanged.Repositories[0].Status != delivery.Pending {
		t.Fatalf("a refused change altered the repository: %+v, %v", unchanged.Repositories[0], err)
	}
	events, err := f.db.DeliveryEvents(f.ctx, group.UID, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("a refused change left an event: %+v, %v", events, err)
	}
}

func TestPlannedGroupsAreInertUntilAcceptance(t *testing.T) {
	f := newDeliveryFixture(t)
	group := f.plan(delivery.LocalCommits, 1)
	if err := f.db.SaveDeliveryPlan(f.ctx, issueUID, 1, group); err != nil {
		t.Fatal(err)
	}
	if _, err := f.change(group.Repositories[0].UID, delivery.Pending, delivery.Committing, store.Fields{}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a PLANNED group accepted work: %v", err)
	}
	if _, err := f.db.IssueDelivery(f.ctx, issueUID, 0); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("a PLANNED group is visible as the issue's delivery: %v", err)
	}
	// Replanning before acceptance replaces the earlier plan.
	replanned := f.plan(delivery.ExportPatches, 1)
	replanned.UID = "group-replaced"
	if err := f.db.SaveDeliveryPlan(f.ctx, issueUID, 1, replanned); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.DeliveryGroup(f.ctx, group.UID); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("the replaced plan is still stored: %v", err)
	}
	f.checkpoint("ACCEPTED", 1)
	if err := f.db.SaveDeliveryPlan(f.ctx, issueUID, 1, f.plan(delivery.KeepIsolated, 1)); !errors.Is(err, store.ErrStale) {
		t.Fatalf("an accepted attempt's plan was replaced: %v", err)
	}
	latest, err := f.db.IssueDelivery(f.ctx, issueUID, 0)
	if err != nil || latest.UID != "group-replaced" || latest.Policy != delivery.ExportPatches {
		t.Fatalf("IssueDelivery() = %+v, %v", latest, err)
	}
}

func TestAcceptanceWithoutAGroupStillMarksTheIssueDone(t *testing.T) {
	f := newDeliveryFixture(t)
	f.checkpoint("ACCEPTED", 1)
	if got := f.issueStatus(); got != workmodel.Done {
		t.Fatalf("an accepted attempt without a delivery plan keeps today's behaviour: issue %s", got)
	}
}

func TestRecoveryRevisionBindsRetries(t *testing.T) {
	f := newDeliveryFixture(t)
	group := f.accept(f.plan(delivery.ExportPatches, 1))
	uid := group.Repositories[0].UID
	if _, err := f.change(uid, delivery.Pending, delivery.Preparing, store.Fields{}); err != nil {
		t.Fatal(err)
	}
	failed, err := f.change(uid, delivery.Preparing, delivery.Failed, store.Fields{
		Recovery: &deliveryapi.Recovery{
			Class:      delivery.RecoveryRetryable,
			Reason:     "disk full",
			NextAction: "Free space and retry.",
		},
	})
	if err != nil || failed.Recovery.Revision != 1 || !failed.Recovery.RetryAllowed() {
		t.Fatalf("failure = %+v, %v", failed.Recovery, err)
	}
	stale := 0
	retry := store.Change{
		UID:                      uid,
		From:                     delivery.Failed,
		To:                       delivery.Pending,
		ExpectedRecoveryRevision: &stale,
		Set:                      store.Fields{Recovery: &deliveryapi.Recovery{Class: delivery.RecoveryNone}},
		Event:                    deliveryapi.Event{Kind: "RETRY", Actor: delivery.ActorDirector},
	}
	_, err = f.db.ChangeRepository(f.ctx, retry)
	if !errors.Is(err, store.ErrStale) {
		t.Fatalf("a retry of an older failure was accepted: %v", err)
	}
	current := failed.Recovery.Revision
	change := store.Change{
		UID:                      uid,
		From:                     delivery.Failed,
		To:                       delivery.Pending,
		ExpectedRecoveryRevision: &current,
		Set:                      store.Fields{Recovery: &deliveryapi.Recovery{Class: delivery.RecoveryNone}},
		Event:                    deliveryapi.Event{Kind: "RETRY", Actor: delivery.ActorDirector},
	}
	retried, err := f.db.ChangeRepository(f.ctx, change)
	if err != nil || retried.Status != delivery.Pending || retried.Recovery.Revision != 2 || retried.Recovery.Class != delivery.RecoveryNone {
		t.Fatalf("retry = %+v, %v", retried, err)
	}
}

func TestOperationsAreIdempotentAndKeepTheirFirstIntent(t *testing.T) {
	f := newDeliveryFixture(t)
	group := f.accept(f.plan(delivery.PullRequests, 1))
	uid := group.Repositories[0].UID
	first, err := f.db.StartOperation(f.ctx, uid, delivery.Push, json.RawMessage(`{"commit":"c1"}`))
	if err != nil || first.Resumed || first.Attempts != 1 || first.Status != delivery.OperationPending {
		t.Fatalf("first start = %+v, %v", first, err)
	}
	pending, err := f.db.PendingOperations(f.ctx)
	if err != nil || len(pending) != 1 || pending[0].RepositoryUID != uid || pending[0].Kind != delivery.Push {
		t.Fatalf("PendingOperations() = %+v, %v", pending, err)
	}
	// A restart finds the same record and the original intent, not a new one.
	again, err := f.db.StartOperation(f.ctx, uid, delivery.Push, json.RawMessage(`{"commit":"other"}`))
	if err != nil || !again.Resumed || again.Attempts != 2 || string(again.Intent) != `{"commit":"c1"}` {
		t.Fatalf("second start = %+v, %v", again, err)
	}
	if err := f.db.FinishOperation(f.ctx, uid, delivery.Push, delivery.OperationSucceeded, json.RawMessage(`{"head":"c1"}`), ""); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishOperation(f.ctx, uid, delivery.Push, delivery.OperationSucceeded, json.RawMessage(`{"head":"c1"}`), ""); err != nil {
		t.Fatalf("recording the same outcome again failed: %v", err)
	}
	if err := f.db.FinishOperation(f.ctx, uid, delivery.Push, delivery.OperationFailed, nil, "late failure"); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a confirmed operation was overwritten: %v", err)
	}
	done, err := f.db.StartOperation(f.ctx, uid, delivery.Push, nil)
	if err != nil || done.Status != delivery.OperationSucceeded || string(done.Result) != `{"head":"c1"}` || !done.Resumed {
		t.Fatalf("a finished operation must report its result without running again: %+v, %v", done, err)
	}
	if pending, _ := f.db.PendingOperations(f.ctx); len(pending) != 0 {
		t.Fatalf("a finished operation is still pending: %+v", pending)
	}
	if _, err := f.db.StartOperation(f.ctx, uid, delivery.CreatePullRequest, json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishOperation(f.ctx, uid, delivery.CreatePullRequest, delivery.OperationFailed, nil, "provider unavailable"); err != nil {
		t.Fatal(err)
	}
	retry, err := f.db.StartOperation(f.ctx, uid, delivery.CreatePullRequest, json.RawMessage(`{}`))
	if err != nil || retry.Status != delivery.OperationPending || retry.Attempts != 2 || retry.Error != "" {
		t.Fatalf("a failed operation is not restartable: %+v, %v", retry, err)
	}
	if err := f.db.FinishOperation(f.ctx, uid, delivery.Push, delivery.OperationStatus("DONE"), nil, ""); err == nil {
		t.Fatal("an undeclared operation status was accepted")
	}
}

func TestHistoryAndProjectQueries(t *testing.T) {
	f := newDeliveryFixture(t)
	first := f.accept(f.plan(delivery.KeepIsolated, 1))
	// Attempt 2 is recorded the way a fresh start would record it.
	if _, err := f.db.db.ExecContext(f.ctx, `INSERT INTO execution_attempts(execution_id, number, status, started_at, updated_at)
		SELECT id, 2, 'IN_REVIEW', ?, ? FROM executions`, utcNow(), utcNow()); err != nil {
		t.Fatal(err)
	}
	second := f.accept(f.plan(delivery.PullRequests, 2))
	history, err := f.db.IssueDeliveries(f.ctx, issueUID, 0, 10)
	if err != nil || len(history) != 2 || history[0].Attempt != 2 || history[1].Attempt != 1 {
		t.Fatalf("IssueDeliveries() = %+v, %v", history, err)
	}
	older, err := f.db.IssueDeliveries(f.ctx, issueUID, 2, 10)
	if err != nil || len(older) != 1 || older[0].UID != first.UID || older[0].Status != delivery.GroupCompleted {
		t.Fatalf("history before attempt 2 = %+v, %v (an earlier attempt's delivery must be preserved)", older, err)
	}
	if bounded, err := f.db.IssueDeliveries(f.ctx, issueUID, 0, 1); err != nil || len(bounded) != 1 {
		t.Fatalf("limit ignored: %+v, %v", bounded, err)
	}
	if byAttempt, err := f.db.IssueDelivery(f.ctx, issueUID, 1); err != nil || byAttempt.UID != first.UID {
		t.Fatalf("IssueDelivery(1) = %+v, %v", byAttempt, err)
	}
	projects, err := f.db.ProjectDeliveries(f.ctx, "project-1")
	if err != nil || len(projects) != 1 || projects[0].UID != second.UID {
		t.Fatalf("ProjectDeliveries() = %+v, %v; want only the latest attempt", projects, err)
	}
	if other, err := f.db.ProjectDeliveries(f.ctx, "other-project"); err != nil || len(other) != 0 {
		t.Fatalf("another project sees these deliveries: %+v, %v", other, err)
	}
	open, err := f.db.OpenDeliveries(f.ctx)
	if err != nil || len(open) != 1 || open[0].UID != second.UID {
		t.Fatalf("OpenDeliveries() = %+v, %v", open, err)
	}

	uid := second.Repositories[0].UID
	steps := []struct {
		from, to delivery.RepositoryStatus
		set      store.Fields
	}{
		{delivery.Pending, delivery.Committing, store.Fields{}},
		{delivery.Committing, delivery.Pushing, store.Fields{}},
		{delivery.Pushing, delivery.Completed, store.Fields{
			PullRequest: &deliveryapi.PullRequest{Number: 5, URL: "https://github.com/o/r/pull/5", Head: "h1"},
		}},
	}
	for _, step := range steps {
		if _, err := f.change(uid, step.from, step.to, step.set); err != nil {
			t.Fatal(err)
		}
	}
	done, err := f.db.DeliveryGroup(f.ctx, second.UID)
	if err != nil || done.Repositories[0].PullRequest.Number != 5 || done.Repositories[0].CompletedAt == "" {
		t.Fatalf("the draft pull request was not kept: %+v, %v", done.Repositories[0], err)
	}
	events, err := f.db.DeliveryEvents(f.ctx, second.UID, 2)
	if err != nil || len(events) != 2 || events[0].Seq >= events[1].Seq || events[1].RepositoryPath == "" {
		t.Fatalf("DeliveryEvents() = %+v, %v; want the newest two, oldest first", events, err)
	}
}
