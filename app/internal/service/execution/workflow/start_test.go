package workflow

import (
	"errors"
	"slices"
	"testing"

	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

func TestScopedKeepsTheIssuesRepositoriesInLinkOrder(t *testing.T) {
	linked := []models.Repository{{ID: 3, Name: "api"}, {ID: 1, Name: "web"}, {ID: 2, Name: "docs"}}
	all, err := scoped(linked, models.IssueScope{})
	if err != nil || !slices.Equal(ids(all), []int64{3, 1, 2}) {
		t.Fatalf("an empty scope = %v, %v; want every linked repository", ids(all), err)
	}
	some, err := scoped(linked, models.IssueScope{RepositoryIDs: []int64{2, 3, 3}})
	if err != nil || !slices.Equal(ids(some), []int64{3, 2}) {
		t.Fatalf("a scope of 2 and 3 = %v, %v", ids(some), err)
	}
	_, err = scoped(linked, models.IssueScope{RepositoryIDs: []int64{3, 9}})
	if !errors.Is(err, erp.IssueScopeInvalid) {
		t.Fatalf("a scope naming an unlinked repository = %v, want %v", err, erp.IssueScopeInvalid)
	}
}

func TestRequestRecordsTheIssuesBaseBranch(t *testing.T) {
	issue := workapi.Issue{Issue: models.Issue{Title: "t", WorkspacePolicy: models.WorkspacePolicyIsolated,
		CommitPolicy: models.CommitPolicyNoCommits, Scope: models.IssueScope{BaseBranch: "release/1.4"}}}
	request := requestOf(issue, teamapi.Agent{}, teamapi.Agent{})
	if request.BaseBranch != "release/1.4" {
		t.Fatalf("request base branch = %q", request.BaseBranch)
	}
}

func ids(repositories []models.Repository) []int64 {
	out := make([]int64, 0, len(repositories))
	for _, repository := range repositories {
		out = append(out, repository.ID)
	}
	return out
}
