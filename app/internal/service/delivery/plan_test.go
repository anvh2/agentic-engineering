package delivery

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/go-logr/logr"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

type projectStore struct {
	Store
	project projectapi.Project
}

func (p projectStore) Project(context.Context, int64) (projectapi.Project, error) {
	return p.project, nil
}

// checkedOutGit reports the canonical checkout's current branch, the target
// a delivery falls back to when the issue names no base branch.
type checkedOutGit struct {
	Git
	branch string
}

func (g checkedOutGit) TargetBranch(context.Context, string) (string, error) { return g.branch, nil }

func TestPlanTargetsTheIssueBaseBranchOverTheCheckedOutBranch(t *testing.T) {
	project := projectapi.Project{Project: models.Project{ID: 1}, Repositories: []models.Repository{{ID: 7, Name: "api", LocalPath: "/work/api"}}}
	s := &service{store: projectStore{project: project}, git: checkedOutGit{branch: "main"}, log: logr.Discard()}
	handoff := exemodels.DeliveryHandoff{
		IssueID: 1, IssueKey: "AEP-1", Title: "work", ProjectID: 1, AttemptNumber: 1,
		Policy:       models.DeliveryPolicyKeepIsolated,
		Repositories: []exemodels.DeliveryHandoffRepository{{RepositoryID: 7, Name: "api", Path: "/work/api"}},
	}
	current, err := s.Preview(context.Background(), handoff)
	if err != nil || current.Repositories[0].TargetBranch != "main" {
		t.Fatalf("without a base branch the plan = %+v, %v; want the checked-out branch", current, err)
	}
	handoff.BaseBranch = "release/1.4"
	based, err := s.Preview(context.Background(), handoff)
	if err != nil || based.Repositories[0].TargetBranch != "release/1.4" {
		t.Fatalf("with a base branch the plan = %+v, %v; want release/1.4", based, err)
	}
	if based.Revision == current.Revision {
		t.Fatal("a different target branch must change the plan revision")
	}
}

// movedGit is a canonical checkout that switched to a branch which does not
// hold the commit the issue started from.
type movedGit struct {
	checkedOutGit
}

func (movedGit) VerifySnapshot(context.Context, string, workspace.Reviewed) (string, error) {
	return "", nil
}
func (movedGit) Contains(context.Context, string, string, string) (bool, error) { return false, nil }
func (movedGit) ResolveRemote(context.Context, string, string) (workspace.Remote, error) {
	return workspace.Remote{}, errors.New("no remote in this test")
}

func TestAPullRequestIsBlockedWhenTheCheckoutLeftTheIssueBase(t *testing.T) {
	project := projectapi.Project{Project: models.Project{ID: 1}, Repositories: []models.Repository{{ID: 7, Name: "api", LocalPath: "/work/api"}}}
	s := &service{store: projectStore{project: project}, git: movedGit{checkedOutGit{branch: "main"}}, log: logr.Discard()}
	handoff := exemodels.DeliveryHandoff{
		IssueID: 1, IssueKey: "AEP-1", Title: "work", ProjectID: 1, AttemptNumber: 1,
		Policy:       models.DeliveryPolicyPullRequests,
		Repositories: []exemodels.DeliveryHandoffRepository{{RepositoryID: 7, Name: "api", Path: "/work/api"}},
	}
	view, err := s.Preview(context.Background(), handoff)
	if err != nil || !slices.ContainsFunc(view.Blockers, func(b string) bool { return strings.Contains(b, "does not hold the commit the issue started from") }) {
		t.Fatalf("a pull request onto a branch without the issue base must be blocked: %+v, %v", view.Blockers, err)
	}
	for _, policy := range []models.DeliveryPolicy{models.DeliveryPolicyLocalCommits, models.DeliveryPolicyExportPatches} {
		handoff.Policy = policy
		view, err := s.Preview(context.Background(), handoff)
		if err != nil || len(view.Blockers) != 0 {
			t.Fatalf("%s does not target a branch and must not be blocked: %+v, %v", policy, view.Blockers, err)
		}
	}
	handoff.Policy, handoff.BaseBranch = models.DeliveryPolicyPullRequests, "main"
	if view, _ := s.Preview(context.Background(), handoff); slices.ContainsFunc(view.Blockers, func(b string) bool { return strings.Contains(b, "started from") }) {
		t.Fatalf("an issue that names its base branch targets that branch: %+v", view.Blockers)
	}
}

func TestAPullRequestTargetsTheBranchTheIssueStartedFrom(t *testing.T) {
	project := projectapi.Project{Project: models.Project{ID: 1}, Repositories: []models.Repository{{ID: 7, Name: "api", LocalPath: "/work/api"}}}
	// The canonical checkout is on main now, but the issue started on feature/payments.
	s := &service{store: projectStore{project: project}, git: checkedOutGit{branch: "main"}, log: logr.Discard()}
	handoff := exemodels.DeliveryHandoff{
		IssueID: 1, IssueKey: "AEP-1", Title: "work", ProjectID: 1, AttemptNumber: 1,
		Policy:       models.DeliveryPolicyKeepIsolated,
		Repositories: []exemodels.DeliveryHandoffRepository{{RepositoryID: 7, Name: "api", Path: "/work/api", StartBranch: "feature/payments"}},
	}
	view, err := s.Preview(context.Background(), handoff)
	if err != nil || view.Repositories[0].TargetBranch != "feature/payments" {
		t.Fatalf("the plan = %+v, %v; want the branch the issue started from", view, err)
	}
	handoff.BaseBranch = "release/1.4"
	if view, err := s.Preview(context.Background(), handoff); err != nil || view.Repositories[0].TargetBranch != "release/1.4" {
		t.Fatalf("the plan = %+v, %v; a chosen base branch still wins", view, err)
	}
}
