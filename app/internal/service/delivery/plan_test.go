package delivery

import (
	"context"
	"testing"

	"github.com/go-logr/logr"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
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
