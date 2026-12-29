package work

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-logr/logr"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

type guards struct {
	editable, idle []int64
	refuse         error
}

func (g *guards) WhileEditable(id int64, edit func() error) error {
	g.editable = append(g.editable, id)
	if g.refuse != nil {
		return g.refuse
	}
	return edit()
}

func (g *guards) WhileIdle(id int64, complete func() error) error {
	g.idle = append(g.idle, id)
	if g.refuse != nil {
		return g.refuse
	}
	return complete()
}

func newService(t *testing.T) (Service, *sqlite.Store, *guards, int64) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.OpenStore(ctx, filepath.Join(t.TempDir(), "work.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	project, err := db.SaveProject(ctx, projectapi.Project{Project: models.Project{Name: "Antra", Key: "AEP", DeliveryPolicy: models.DeliveryPolicyKeepIsolated}})
	if err != nil {
		t.Fatal(err)
	}
	executions := &guards{}
	return New(db, executions, logr.Discard()), db, executions, project
}

func draft(project int64) models.Issue {
	return models.Issue{
		ProjectID:       project,
		Title:           "  Add the board  ",
		Priority:        models.IssuePriorityHigh,
		Status:          models.IssueStatusTodo,
		WorkspacePolicy: models.WorkspacePolicyIsolated,
		CommitPolicy:    models.CommitPolicyNoCommits,
	}
}

func TestSaveCreatesAnIssueWithItsKeyAndUpdatesItThroughTheExecutionGuard(t *testing.T) {
	ctx := context.Background()
	svc, _, executions, project := newService(t)

	created, err := svc.Save(ctx, draft(project))
	if err != nil {
		t.Fatal(err)
	}
	if created.Key != "AEP-1" || created.Title != "Add the board" || created.Version != 1 || len(executions.editable) != 0 {
		t.Fatalf("created = %+v, guards = %+v", created.Issue, executions)
	}
	edit := created.Issue
	edit.Status = models.IssueStatusInProgress
	updated, err := svc.Save(ctx, edit)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != models.IssueStatusInProgress || updated.Version != 2 || len(executions.editable) != 1 || executions.editable[0] != created.ID {
		t.Fatalf("updated = %+v, guards = %+v", updated.Issue, executions)
	}
	if _, err := svc.Save(ctx, edit); !errors.Is(err, erp.Conflict) {
		t.Fatalf("a stale version = %v, want conflict", err)
	}
}

func TestSaveRefusesInvalidIssuesBeforeTouchingTheStore(t *testing.T) {
	svc, db, _, project := newService(t)
	reviewer := int64(7)
	cases := map[string]func(*models.Issue){
		"blank title":              func(i *models.Issue) { i.Title = "   " },
		"no project":               func(i *models.Issue) { i.ProjectID = 0 },
		"unknown status":           func(i *models.Issue) { i.Status = "LATER" },
		"unknown priority":         func(i *models.Issue) { i.Priority = "NOW" },
		"a new issue that is Done": func(i *models.Issue) { i.Status = models.IssueStatusDone },
		"current checkout with commits": func(i *models.Issue) {
			i.WorkspacePolicy, i.CommitPolicy = models.WorkspacePolicyCurrent, models.CommitPolicyAllowCommits
		},
		"too much text":              func(i *models.Issue) { i.Description = strings.Repeat("x", 129*1024) },
		"same assignee and reviewer": func(i *models.Issue) { i.AssigneeID, i.ReviewerID = &reviewer, &reviewer },
	}
	for name, change := range cases {
		issue := draft(project)
		change(&issue)
		if _, err := svc.Save(context.Background(), issue); err == nil || errors.Is(err, erp.IssueExecutionFailed) {
			t.Errorf("%s = %v, want a validation error", name, err)
		}
	}
	issues, err := db.Issues(context.Background())
	if err != nil || len(issues) != 0 {
		t.Fatalf("a refused issue was stored: %v, %v", issues, err)
	}
}

func TestSaveMapsMissingRowsToNotFoundAndGuardRefusalsThrough(t *testing.T) {
	ctx := context.Background()
	svc, _, executions, project := newService(t)
	if _, err := svc.Save(ctx, models.Issue{ProjectID: 404, Title: "x", Priority: models.IssuePriorityLow, Status: models.IssueStatusTodo, WorkspacePolicy: models.WorkspacePolicyIsolated, CommitPolicy: models.CommitPolicyNoCommits}); !errors.Is(err, erp.NotFound) {
		t.Fatalf("a missing project = %v", err)
	}
	created, err := svc.Save(ctx, draft(project))
	if err != nil {
		t.Fatal(err)
	}
	executions.refuse = erp.Conflict
	if _, err := svc.Save(ctx, created.Issue); !errors.Is(err, erp.Conflict) {
		t.Fatalf("an execution that blocks editing = %v", err)
	}
}

func TestCompleteManuallyWaitsForTheIssueToBeIdleAndBoundsTheReason(t *testing.T) {
	ctx := context.Background()
	svc, _, executions, project := newService(t)
	created, err := svc.Save(ctx, draft(project))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CompleteManually(ctx, created.ID, created.Version, strings.Repeat("x", 2001)); !errors.Is(err, erp.IssueCompletionReason) {
		t.Fatalf("a long reason = %v", err)
	}
	done, err := svc.CompleteManually(ctx, created.ID, created.Version, "  shipped by hand ")
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != models.IssueStatusDone || len(executions.idle) != 1 {
		t.Fatalf("done = %+v, guards = %+v", done.Issue, executions)
	}
	var reason string
	for _, activity := range done.Activities {
		if activity.Kind == models.IssueActivityKindCompletedManually {
			reason = activity.Metadata.Reason
		}
	}
	if reason != "shipped by hand" {
		t.Fatalf("reason = %q", reason)
	}
	if _, err := svc.CompleteManually(ctx, created.ID, done.Version, "again"); !errors.Is(err, erp.Conflict) {
		t.Fatalf("completing a Done issue = %v", err)
	}
	if _, err := svc.CompleteManually(ctx, 404, 1, "x"); !errors.Is(err, erp.NotFound) {
		t.Fatalf("a missing issue = %v", err)
	}
}

func TestSaveKeepsAnIssueScopeOnTheProjectsRepositories(t *testing.T) {
	ctx := context.Background()
	svc, db, _, project := newService(t)
	linked, err := db.Project(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	linked.Repositories = []models.Repository{{Name: "api", LocalPath: "/work/api"}, {Name: "web", LocalPath: "/work/web"}}
	if _, err := db.SaveProject(ctx, linked); err != nil {
		t.Fatal(err)
	}
	if linked, err = db.Project(ctx, project); err != nil {
		t.Fatal(err)
	}
	otherID, err := db.SaveProject(ctx, projectapi.Project{Project: models.Project{Name: "Other", Key: "OTH", DeliveryPolicy: models.DeliveryPolicyKeepIsolated},
		Repositories: []models.Repository{{Name: "ops", LocalPath: "/work/ops"}}})
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.Project(ctx, otherID)
	if err != nil {
		t.Fatal(err)
	}
	api, web, ops := linked.Repositories[0].ID, linked.Repositories[1].ID, other.Repositories[0].ID

	issue := draft(project)
	issue.Scope = models.IssueScope{RepositoryIDs: []int64{web, api, web}, BaseBranch: "  release/1.4 "}
	created, err := svc.Save(ctx, issue)
	if err != nil {
		t.Fatal(err)
	}
	want := models.IssueScope{RepositoryIDs: []int64{min(api, web), max(api, web)}, BaseBranch: "release/1.4"}
	if !equalScope(created.Scope, want) {
		t.Fatalf("stored scope = %+v, want %+v", created.Scope, want)
	}

	edit := created.Issue
	edit.Scope = models.IssueScope{RepositoryIDs: []int64{ops}}
	if _, err := svc.Save(ctx, edit); !errors.Is(err, erp.IssueScopeInvalid) || !errors.Is(err, erp.IssueInvalid) {
		t.Fatalf("a repository of another project = %v, want %v", err, erp.IssueScopeInvalid)
	}
	edit.Scope = models.IssueScope{}
	cleared, err := svc.Save(ctx, edit)
	if err != nil || len(cleared.Scope.RepositoryIDs) != 0 || cleared.Scope.BaseBranch != "" {
		t.Fatalf("clearing the scope = %+v, %v", cleared.Scope, err)
	}
	stored, err := db.Issue(ctx, created.ID)
	if err != nil || !equalScope(stored.Scope, models.IssueScope{}) {
		t.Fatalf("reloaded scope = %+v, %v", stored.Scope, err)
	}
}

func TestSaveRefusesABaseBranchGitWouldNotAcceptOrThatNeedsTheCurrentCheckout(t *testing.T) {
	svc, db, _, project := newService(t)
	cases := map[string]func(*models.Issue){
		"spaces":             func(i *models.Issue) { i.Scope.BaseBranch = "release 1.4" },
		"dot dot":            func(i *models.Issue) { i.Scope.BaseBranch = "main..dev" },
		"option":             func(i *models.Issue) { i.Scope.BaseBranch = "-main" },
		"too long":           func(i *models.Issue) { i.Scope.BaseBranch = strings.Repeat("b", 121) },
		"lock suffix":        func(i *models.Issue) { i.Scope.BaseBranch = "main.lock" },
		"current checkout":   func(i *models.Issue) { i.WorkspacePolicy, i.Scope.BaseBranch = models.WorkspacePolicyCurrent, "main" },
		"repository id zero": func(i *models.Issue) { i.Scope.RepositoryIDs = []int64{0} },
		"more than any project has": func(i *models.Issue) {
			for id := range int64(projectapi.MaxRepositories + 1) {
				i.Scope.RepositoryIDs = append(i.Scope.RepositoryIDs, id+1)
			}
		},
	}
	for name, change := range cases {
		issue := draft(project)
		change(&issue)
		if _, err := svc.Save(context.Background(), issue); !errors.Is(err, erp.IssueScopeInvalid) {
			t.Errorf("%s = %v, want %v", name, err, erp.IssueScopeInvalid)
		}
	}
	issues, err := db.Issues(context.Background())
	if err != nil || len(issues) != 0 {
		t.Fatalf("a refused issue was stored: %v, %v", issues, err)
	}
}

func equalScope(a, b models.IssueScope) bool {
	return a.BaseBranch == b.BaseBranch && slices.Equal(a.RepositoryIDs, b.RepositoryIDs)
}
