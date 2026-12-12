package execution_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// noRemote is a provider boundary that must never be reached by these flows.
type noRemote struct{ t *testing.T }

func (p noRemote) FindPullRequest(context.Context, remote.Repository, string) (remote.PullRequest, bool, error) {
	p.t.Error("the provider was asked about a pull request")
	return remote.PullRequest{}, false, errors.New("no provider")
}

func (p noRemote) CreateDraft(context.Context, remote.CreateRequest) (remote.PullRequest, error) {
	p.t.Error("a pull request was created")
	return remote.PullRequest{}, errors.New("no provider")
}

func (p noRemote) Status(context.Context, remote.Repository, int) (remote.Status, error) {
	p.t.Error("the provider was read")
	return remote.Status{}, errors.New("no provider")
}

func (p noRemote) MarkReady(context.Context, remote.Repository, int) error {
	p.t.Error("a pull request was marked ready")
	return errors.New("no provider")
}

func (p noRemote) Merge(context.Context, remote.Repository, int, string) (remote.PullRequest, error) {
	p.t.Error("a pull request was merged")
	return remote.PullRequest{}, errors.New("no provider")
}

type noRegistry struct{}

func (noRegistry) Available(context.Context, string, string, string) (bool, error) { return false, nil }

func deliveryFixture(t *testing.T) *execfixture.Fixture {
	t.Helper()
	return execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		Delivery:    &execfixture.Delivery{Provider: noRemote{t}, Registry: noRegistry{}},
	})
}

func reviewedChange(t *testing.T, f *execfixture.Fixture) workflowapi.Execution {
	t.Helper()
	view := runToReview(t, f)
	if len(view.Repositories) != 2 {
		t.Fatalf("repositories = %d", len(view.Repositories))
	}
	return view
}

func policyChoice(t *testing.T, f *execfixture.Fixture, policy delivery.Policy) workflowapi.DeliveryChoice {
	t.Helper()
	preview, err := f.Service.PreviewDelivery(context.Background(), f.IssueID, policy)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Blockers) != 0 || preview.Revision == "" || len(preview.Repositories) != 2 {
		t.Fatalf("preview = %+v", preview)
	}
	return workflowapi.DeliveryChoice{Policy: policy, PlanRevision: preview.Revision}
}

func waitUntil(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func current(t *testing.T, f *execfixture.Fixture) deliveryapi.GroupView {
	t.Helper()
	view, ok, err := f.Deliveries.Current(context.Background(), f.Project, f.IssueID)
	if err != nil || !ok {
		t.Fatalf("Current() = %+v, %v, %v", view, ok, err)
	}
	return view
}

func headState(t *testing.T, f *execfixture.Fixture) []string {
	t.Helper()
	var state []string
	for _, dir := range f.Repos {
		state = append(state,
			execfixture.Git(t, dir, "rev-parse", "HEAD"),
			execfixture.Git(t, dir, "status", "--porcelain=v1", "--untracked-files=all", "--", ".", ":(exclude).worktrees"))
	}
	return state
}

func TestKeepIsolatedAcceptanceMarksTheIssueDoneAndRecordsTheDelivery(t *testing.T) {
	f := deliveryFixture(t)
	reviewedChange(t, f)
	choice := policyChoice(t, f, delivery.KeepIsolated)
	view, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "ship it", choice)
	if err != nil || view.Phase != workflowapi.PhaseAccepted {
		t.Fatalf("AcceptWithDelivery() = %s, %v", view.Phase, err)
	}
	if f.IssueStatus(t) != workmodel.Done {
		t.Fatalf("issue = %s", f.IssueStatus(t))
	}
	group := current(t, f)
	if group.Status != "COMPLETED" || group.Policy != "KEEP_ISOLATED" || group.Attempt != 1 || len(group.Repositories) != 2 {
		t.Fatalf("group = %+v", group)
	}
	// A repeated acceptance returns the first result and changes nothing.
	again, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "ship it", choice)
	if err != nil || again.Phase != workflowapi.PhaseAccepted || len(current(t, f).Events) != len(group.Events) {
		t.Fatalf("repeat = %s, %v", again.Phase, err)
	}
}

func TestPlainAcceptStillWorksWithoutAPlan(t *testing.T) {
	f := deliveryFixture(t)
	reviewedChange(t, f)
	view, err := f.Service.Accept(context.Background(), f.IssueID, "")
	if err != nil || view.Phase != workflowapi.PhaseAccepted || f.IssueStatus(t) != workmodel.Done {
		t.Fatalf("Accept() = %s, %v, issue %s", view.Phase, err, f.IssueStatus(t))
	}
	if _, ok, err := f.Deliveries.Current(context.Background(), f.Project, f.IssueID); err != nil || ok {
		t.Fatalf("a plain acceptance created a delivery: %v, %v", ok, err)
	}
}

func TestExportPatchesDeliversAfterAcceptanceWithoutTouchingTheCheckouts(t *testing.T) {
	f := deliveryFixture(t)
	reviewedChange(t, f)
	before := headState(t, f)
	view, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", policyChoice(t, f, delivery.ExportPatches))
	if err != nil || view.Phase != workflowapi.PhaseAccepted {
		t.Fatalf("AcceptWithDelivery() = %s, %v", view.Phase, err)
	}
	waitUntil(t, "the issue to be done", func() bool { return f.IssueStatus(t) == workmodel.Done })
	group := current(t, f)
	if group.Status != "COMPLETED" {
		t.Fatalf("group = %+v", group)
	}
	for _, repository := range group.Repositories {
		data, err := os.ReadFile(repository.PatchPath)
		if err != nil || !strings.Contains(string(data), "diff --git") {
			t.Fatalf("%s: patch %q: %v", repository.Path, repository.PatchPath, err)
		}
	}
	for i, state := range headState(t, f) {
		if state != before[i] {
			t.Fatal("an original checkout changed")
		}
	}
}

func TestLocalCommitsDeliverDedicatedBranchesPerRepository(t *testing.T) {
	f := deliveryFixture(t)
	reviewedChange(t, f)
	before := headState(t, f)
	if _, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", policyChoice(t, f, delivery.LocalCommits)); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the issue to be done", func() bool { return f.IssueStatus(t) == workmodel.Done })
	for _, repository := range current(t, f).Repositories {
		if repository.Status != "COMPLETED" || repository.Commit == "" || !strings.HasPrefix(repository.Branch, "delivery/fix-") {
			t.Fatalf("repository = %+v", repository)
		}
		if got := strings.TrimSpace(execfixture.Git(t, repository.Path, "rev-parse", "refs/heads/"+repository.Branch)); got != repository.Commit {
			t.Fatalf("branch %s = %s, want %s", repository.Branch, got, repository.Commit)
		}
	}
	for i, state := range headState(t, f) {
		if state != before[i] {
			t.Fatal("an original checkout changed")
		}
	}
}

func TestRemoteDeliveryWithoutAUsableRemoteIsRefusedAndAcceptsNothing(t *testing.T) {
	f := deliveryFixture(t)
	reviewedChange(t, f)
	preview, err := f.Service.PreviewDelivery(context.Background(), f.IssueID, delivery.PullRequests)
	if err != nil || len(preview.Blockers) == 0 {
		t.Fatalf("preview = %+v, %v: a repository without a remote must block", preview, err)
	}
	choice := workflowapi.DeliveryChoice{
		Policy:              delivery.PullRequests,
		PlanRevision:        preview.Revision,
		RemoteAuthorized:    true,
		DependencyConfirmed: true,
	}
	if _, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", choice); !errors.Is(err, erp.DeliveryInvalid) {
		t.Fatalf("AcceptWithDelivery() = %v", err)
	}
	if f.View(t).Phase != workflowapi.PhaseInReview || f.IssueStatus(t) != workmodel.InReview {
		t.Fatalf("phase %s, issue %s: a refused acceptance must leave the review untouched", f.View(t).Phase, f.IssueStatus(t))
	}
	if _, ok, _ := f.Deliveries.Current(context.Background(), f.Project, f.IssueID); ok {
		t.Fatal("a refused acceptance left a delivery")
	}
}

func TestAPlanTheDirectorDidNotReviewIsRefused(t *testing.T) {
	f := deliveryFixture(t)
	reviewedChange(t, f)
	choice := workflowapi.DeliveryChoice{Policy: delivery.LocalCommits, PlanRevision: "something-else"}
	if _, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", choice); !errors.Is(err, erp.DeliveryPlanChanged) {
		t.Fatalf("AcceptWithDelivery() = %v", err)
	}
	if f.View(t).Phase != workflowapi.PhaseInReview {
		t.Fatalf("phase = %s", f.View(t).Phase)
	}
}

func TestDeliveryNeedsIsolatedWorkspaces(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		Policy:      workmodel.Current,
		Delivery:    &execfixture.Delivery{Provider: noRemote{t}, Registry: noRegistry{}},
	})
	reviewedChange(t, f)
	preview, err := f.Service.PreviewDelivery(context.Background(), f.IssueID, delivery.LocalCommits)
	if err != nil || len(preview.Blockers) == 0 || !strings.Contains(strings.Join(preview.Blockers, " "), "isolated") {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	choice := workflowapi.DeliveryChoice{Policy: delivery.LocalCommits, PlanRevision: preview.Revision}
	if _, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", choice); !errors.Is(err, erp.DeliveryInvalid) {
		t.Fatalf("AcceptWithDelivery() = %v", err)
	}
}

func TestDeliveryResumesAfterARestartAndHistorySurvivesAFreshAttempt(t *testing.T) {
	f := deliveryFixture(t)
	reviewedChange(t, f)
	if _, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", policyChoice(t, f, delivery.LocalCommits)); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the first attempt to be delivered", func() bool { return f.IssueStatus(t) == workmodel.Done })
	first := current(t, f)
	f.Restart(t)
	if got := current(t, f); got.ID != first.ID || got.Status != "COMPLETED" || f.IssueStatus(t) != workmodel.Done {
		t.Fatalf("after the restart = %+v, issue %s", got, f.IssueStatus(t))
	}

	// Reopen and run a fresh attempt. The first delivery stays as history.
	issue, err := f.DB.WorkingIssue(context.Background(), f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	issue.Status = workmodel.Todo
	if _, err := f.Work.Save(context.Background(), issue); err != nil {
		t.Fatal(err)
	}
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "again\n", "1/lib.txt": "v3\n"}))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.StartIssue(t, f.IssueID, true)
	view := f.Wait(t, workflowapi.PhaseInReview)
	if view.Attempt != 2 {
		t.Fatalf("attempt = %d", view.Attempt)
	}
	if _, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", policyChoice(t, f, delivery.KeepIsolated)); err != nil {
		t.Fatal(err)
	}
	second := current(t, f)
	if second.Attempt != 2 || second.ID == first.ID || second.Policy != "KEEP_ISOLATED" {
		t.Fatalf("current delivery = %+v", second)
	}
	history, err := f.Deliveries.History(context.Background(), f.Project, f.IssueID, 0, 10)
	if err != nil || len(history) != 1 || history[0].ID != first.ID || history[0].Policy != "LOCAL_COMMITS" || history[0].Status != "COMPLETED" {
		t.Fatalf("History() = %+v, %v", history, err)
	}
	for _, repository := range history[0].Repositories {
		if got := strings.TrimSpace(execfixture.Git(t, repository.Path, "rev-parse", "refs/heads/"+repository.Branch)); got != repository.Commit {
			t.Fatalf("the earlier delivery branch %s moved", repository.Branch)
		}
	}
	project, err := f.Deliveries.Project(context.Background(), f.Project)
	if err != nil || len(project) != 1 || project[0].ID != second.ID {
		t.Fatalf("Project() = %+v, %v", project, err)
	}
	if other, err := f.Deliveries.Project(context.Background(), "another-project"); err != nil || len(other) != 0 {
		t.Fatalf("another project sees these deliveries: %+v, %v", other, err)
	}
	if _, ok, err := f.Deliveries.Current(context.Background(), "another-project", f.IssueID); err != nil || ok {
		t.Fatalf("another project reads this issue's delivery: %v, %v", ok, err)
	}
	if other, err := f.Deliveries.History(context.Background(), "another-project", f.IssueID, 0, 10); err != nil || len(other) != 0 {
		t.Fatalf("another project reads this issue's history: %+v, %v", other, err)
	}
}
