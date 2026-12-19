package execution_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// releaseBranch adds a release/1.4 branch one commit ahead of the
// repository's checked-out branch, leaves that branch checked out, and
// returns the release commit.
func releaseBranch(t *testing.T, repo string) string {
	t.Helper()
	current := strings.TrimSpace(execfixture.Git(t, repo, "branch", "--show-current"))
	execfixture.Git(t, repo, "switch", "--quiet", "-c", "release/1.4")
	execfixture.Git(t, repo, "-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "--quiet", "--allow-empty", "-m", "release")
	commit := strings.TrimSpace(execfixture.Git(t, repo, "rev-parse", "HEAD"))
	execfixture.Git(t, repo, "switch", "--quiet", current)
	return commit
}

func scope(t *testing.T, f *execfixture.Fixture, change func(*models.IssueScope)) {
	t.Helper()
	ctx := context.Background()
	issue, err := f.DB.Issue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	change(&issue.Scope)
	if _, err := f.Work.Save(ctx, issue.Issue); err != nil {
		t.Fatal(err)
	}
}

func repositoryID(t *testing.T, f *execfixture.Fixture, path string) int64 {
	t.Helper()
	project, err := f.DB.Project(context.Background(), f.Project)
	if err != nil {
		t.Fatal(err)
	}
	for _, repository := range project.Repositories {
		if repository.LocalPath == path {
			return repository.ID
		}
	}
	t.Fatalf("no linked repository at %s", path)
	return 0
}

func TestIssueScopeWorksOnlyInTheChosenRepositoryFromItsBaseBranch(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, Delivery: &execfixture.Delivery{Provider: newFakeRemote()}})
	release := releaseBranch(t, f.Repos[0])
	primary := repositoryID(t, f, f.Repos[0])
	scope(t, f, func(s *models.IssueScope) {
		*s = models.IssueScope{RepositoryIDs: []int64{primary}, BaseBranch: "release/1.4"}
	})

	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	if len(view.Repositories) != 1 || view.Repositories[0].Checkout.RepositoryID != primary {
		t.Fatalf("repositories = %+v, want only the primary repository", view.Repositories)
	}
	if view.Repositories[0].Checkout.Base != release || view.Metadata.Request.BaseBranch != "release/1.4" {
		t.Fatalf("base = %s (request %q), want release/1.4 at %s", view.Repositories[0].Checkout.Base, view.Metadata.Request.BaseBranch, release)
	}
	if entries, err := os.ReadDir(filepath.Join(f.Repos[1], ".worktrees")); err == nil && len(entries) > 0 {
		t.Fatalf("the repository outside the issue's scope got worktrees: %v", entries)
	}
	if spec := f.AssigneeAdapter().Specs()[0]; !strings.Contains(spec.Instructions+spec.Prompt, "(base commit "+release+" on branch release/1.4)") {
		t.Fatal("the assignee was not told which branch its worktree starts from")
	}
	preview, err := f.Service.PreviewDelivery(context.Background(), f.IssueID, models.DeliveryPolicyKeepIsolated)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Repositories) != 1 || preview.Repositories[0].TargetBranch != "release/1.4" {
		t.Fatalf("delivery plan = %+v, want release/1.4 as the target", preview.Repositories)
	}
}

func TestIssueBaseBranchMissingFromARepositoryFailsUntilItIsFetched(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	releaseBranch(t, f.Repos[0])
	scope(t, f, func(s *models.IssueScope) { s.BaseBranch = "release/1.4" })

	f.Start(t)
	failed := f.Wait(t, models.ExecutionPhaseFailed)
	if failed.Metadata.Error != erp.IssueBaseBranchMissing.Error() {
		t.Fatalf("error = %q, want %q", failed.Metadata.Error, erp.IssueBaseBranchMissing.Error())
	}
	if entries, err := os.ReadDir(filepath.Join(f.Repos[1], ".worktrees")); err == nil && len(entries) > 0 {
		t.Fatalf("the repository without the branch got worktrees: %v", entries)
	}

	release := releaseBranch(t, f.Repos[1])
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if len(view.Repositories) != 2 || view.Repositories[1].Checkout.Base != release {
		t.Fatalf("after the branch exists the retry = %+v", view.Repositories)
	}
}

func TestRetryRefusesAChangedBaseBranchOnceWorktreesExist(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	releaseBranch(t, f.Repos[0])
	releaseBranch(t, f.Repos[1])
	scope(t, f, func(s *models.IssueScope) { s.BaseBranch = "release/1.4" })
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)

	scope(t, f, func(s *models.IssueScope) { s.BaseBranch = "" })
	if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueRetryChanged) {
		t.Fatalf("retry with a changed base branch = %v, want %v", err, erp.IssueRetryChanged)
	}
	scope(t, f, func(s *models.IssueScope) {
		s.RepositoryIDs = []int64{repositoryID(t, f, f.Repos[0])}
		s.BaseBranch = "release/1.4"
	})
	if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueRetryChanged) {
		t.Fatalf("retry with fewer repositories = %v, want %v", err, erp.IssueRetryChanged)
	}
	fresh, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID, Fresh: true})
	if err != nil {
		t.Fatalf("Start fresh after a scope change = %v", err)
	}
	if len(fresh.Metadata.Repositories) != 1 {
		t.Fatalf("a fresh start records %d repositories, want the 1 in scope", len(fresh.Metadata.Repositories))
	}
	f.WaitIdle(t)
}
