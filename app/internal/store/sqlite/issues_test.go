package sqlite

import (
	"context"
	"errors"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func seedProject(t *testing.T, db *Store, key string) int64 {
	t.Helper()
	id, err := db.SaveProject(context.Background(), api.Project{Project: models.Project{Name: key, Key: key, DeliveryPolicy: models.DeliveryPolicyKeepIsolated}})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newIssue(project int64, title string) models.Issue {
	return models.Issue{
		ProjectID:       project,
		Title:           title,
		Priority:        models.IssuePriorityMedium,
		Status:          models.IssueStatusTodo,
		WorkspacePolicy: models.WorkspacePolicyIsolated,
		CommitPolicy:    models.CommitPolicyNoCommits,
	}
}

func insertExecution(t *testing.T, db *Store, issue int64, phase string) {
	t.Helper()
	_, err := db.db.ExecContext(context.Background(), `INSERT INTO executions(issue_id, phase, version, metadata, created_at, updated_at)
		VALUES (?, ?, 1, '{"request":{}}', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, issue, phase)
	if err != nil {
		t.Fatal(err)
	}
}

func TestIssuesGetPerProjectKeysAndACreatedActivity(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	one, two := seedProject(t, db, "ONE"), seedProject(t, db, "TWO")
	var keys []string
	for _, project := range []int64{one, one, two} {
		id, err := db.CreateIssue(ctx, newIssue(project, "work"))
		if err != nil {
			t.Fatal(err)
		}
		issue, err := db.Issue(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, issue.Key)
		if issue.Version != 1 || len(issue.Activities) != 1 || issue.Activities[0].Kind != models.IssueActivityKindCreated {
			t.Fatalf("created issue = %+v", issue)
		}
	}
	if keys[0] != "ONE-1" || keys[1] != "ONE-2" || keys[2] != "TWO-1" {
		t.Fatalf("keys = %v", keys)
	}
	board, err := db.Issues(ctx)
	if err != nil || len(board) != 3 {
		t.Fatalf("board = %d, %v", len(board), err)
	}
}

func TestIssueUpdateChecksTheVersionAndTheTransitionTable(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "ONE")
	id, err := db.CreateIssue(ctx, newIssue(project, "work"))
	if err != nil {
		t.Fatal(err)
	}
	created, err := db.Issue(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	edit := created.Issue
	edit.Title, edit.Status = "renamed", models.IssueStatusInProgress
	if err := db.UpdateIssue(ctx, edit); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateIssue(ctx, edit); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a replayed version = %v, want stale", err)
	}
	moved, err := db.Issue(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Version != 2 || moved.Title != "renamed" || moved.Status != models.IssueStatusInProgress {
		t.Fatalf("moved = %+v", moved.Issue)
	}
	last := moved.Activities[len(moved.Activities)-1]
	if last.Kind != models.IssueActivityKindStatusChanged || last.Metadata.From != models.IssueStatusTodo || last.Metadata.To != models.IssueStatusInProgress {
		t.Fatalf("last activity = %+v", last)
	}
	skip := moved.Issue
	skip.Status = models.IssueStatusBacklog
	if err := db.UpdateIssue(ctx, skip); !errors.Is(err, store.ErrStale) {
		t.Fatalf("InProgress to Backlog = %v, want stale", err)
	}
	review := moved.Issue
	review.Status = models.IssueStatusInReview
	if err := db.UpdateIssue(ctx, review); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a human moving an issue into review = %v, want stale", err)
	}
	absent := moved.Issue
	absent.ID = 999
	if err := db.UpdateIssue(ctx, absent); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("missing issue = %v", err)
	}
}

func TestIssueRefusesUnknownAssigneesAndProjects(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "ONE")
	ghost := int64(77)
	assigned := newIssue(project, "work")
	assigned.AssigneeID = &ghost
	if _, err := db.CreateIssue(ctx, assigned); !errors.Is(err, store.ErrStale) {
		t.Fatalf("unknown assignee = %v, want stale", err)
	}
	if _, err := db.CreateIssue(ctx, newIssue(404, "work")); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("unknown project = %v, want missing", err)
	}
}

func TestManualCompletionRecordsTheReasonAndBlocksActiveExecutions(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "ONE")
	id, err := db.CreateIssue(ctx, newIssue(project, "work"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CompleteIssueManually(ctx, id, 99, "done by hand"); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a stale version = %v", err)
	}
	insertExecution(t, db, id, "RUNNING")
	if err := db.CompleteIssueManually(ctx, id, 1, "done by hand"); !errors.Is(err, store.ErrStale) {
		t.Fatalf("an active execution = %v", err)
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE executions SET phase = 'STOPPED' WHERE issue_id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if err := db.CompleteIssueManually(ctx, id, 1, "done by hand"); err != nil {
		t.Fatal(err)
	}
	done, err := db.Issue(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != models.IssueStatusDone || done.Version != 2 {
		t.Fatalf("done = %+v", done.Issue)
	}
	kinds := []models.IssueActivityKind{}
	for _, activity := range done.Activities {
		kinds = append(kinds, activity.Kind)
	}
	if len(kinds) != 3 || kinds[1] != models.IssueActivityKindCompletedManually || kinds[2] != models.IssueActivityKindStatusChanged {
		t.Fatalf("activities = %v", kinds)
	}
	last := done.Activities[2].Metadata
	if !last.Override || last.Reason != "done by hand" {
		t.Fatalf("status change = %+v", last)
	}
	reopen := done.Issue
	reopen.Status = models.IssueStatusTodo
	if err := db.UpdateIssue(ctx, reopen); err != nil {
		t.Fatalf("reopen after a stopped execution that was completed by hand: %v", err)
	}
	if err := db.CompleteIssueManually(ctx, id, 3, "again"); err != nil {
		t.Fatal(err)
	}
	if err := db.CompleteIssueManually(ctx, id, 4, "twice"); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a Done issue = %v", err)
	}
}

func TestDoneIssueStaysDoneWhileAnExecutionIsUnsettled(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "ONE")
	id, err := db.CreateIssue(ctx, newIssue(project, "work"))
	if err != nil {
		t.Fatal(err)
	}
	insertExecution(t, db, id, "FAILED")
	if err := db.CompleteIssueManually(ctx, id, 1, "by hand"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `DELETE FROM issue_activities WHERE kind = 'COMPLETED_MANUALLY'`); err != nil {
		t.Fatal(err)
	}
	done, err := db.Issue(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	reopen := done.Issue
	reopen.Status = models.IssueStatusTodo
	if err := db.UpdateIssue(ctx, reopen); !errors.Is(err, store.ErrStale) {
		t.Fatalf("reopen with an execution that was not completed by hand = %v, want stale", err)
	}
}

func TestIssueCommentsReplayByKeyAndRejectAChangedBody(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "ONE")
	id, err := db.CreateIssue(ctx, newIssue(project, "work"))
	if err != nil {
		t.Fatal(err)
	}
	key := "k-1"
	first, err := db.AddIssueComment(ctx, id, models.IssueComment{Key: &key, Actor: models.ActorHuman, Content: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	again, err := db.AddIssueComment(ctx, id, models.IssueComment{Key: &key, Actor: models.ActorHuman, Content: "hello"})
	if err != nil || again.ID != first.ID {
		t.Fatalf("replay = %+v, %v", again, err)
	}
	if _, err := db.AddIssueComment(ctx, id, models.IssueComment{Key: &key, Actor: models.ActorHuman, Content: "other"}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a changed body = %v, want stale", err)
	}
	if _, err := db.AddIssueComment(ctx, id, models.IssueComment{Actor: models.ActorHuman, Content: "no key"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddIssueComment(ctx, 404, models.IssueComment{Actor: models.ActorHuman, Content: "x"}); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("missing issue = %v", err)
	}
	issue, err := db.Issue(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	commented := 0
	for _, activity := range issue.Activities {
		if activity.Kind == models.IssueActivityKindCommented {
			commented++
		}
	}
	if len(issue.Comments) != 2 || commented != 2 {
		t.Fatalf("comments = %d, commented activities = %d, want 2 and 2", len(issue.Comments), commented)
	}
}

func TestIssueActivitiesFollowTheContextActor(t *testing.T) {
	ctx := models.WithActor(context.Background(), models.ActorRuntime)
	db := openProjectStore(t)
	project := seedProject(t, db, "ONE")
	id, err := db.CreateIssue(ctx, newIssue(project, "agent work"))
	if err != nil {
		t.Fatal(err)
	}
	created, err := db.Issue(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	edit := created.Issue
	edit.Status = models.IssueStatusBacklog
	if err := db.UpdateIssue(ctx, edit); err != nil {
		t.Fatal(err)
	}
	moved, err := db.Issue(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(moved.Activities) != 2 {
		t.Fatalf("activities = %+v", moved.Activities)
	}
	for _, activity := range moved.Activities {
		if activity.Actor != models.ActorRuntime {
			t.Fatalf("activity %s actor = %q, want RUNTIME", activity.Kind, activity.Actor)
		}
	}
	human, err := db.CreateIssue(context.Background(), newIssue(project, "director work"))
	if err != nil {
		t.Fatal(err)
	}
	if issue, err := db.Issue(ctx, human); err != nil || issue.Activities[0].Actor != models.ActorHuman {
		t.Fatalf("desktop issue = %+v, %v", issue.Activities, err)
	}
}

func TestIssueScopeStaysOnRepositoriesItsProjectLinks(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	first, err := db.SaveProject(ctx, api.Project{Project: models.Project{Name: "ONE", Key: "ONE", DeliveryPolicy: models.DeliveryPolicyKeepIsolated},
		Repositories: []models.Repository{{Name: "api", LocalPath: "/work/api"}}})
	if err != nil {
		t.Fatal(err)
	}
	second := seedProject(t, db, "TWO")
	project, err := db.Project(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	repository := project.Repositories[0].ID

	issue := newIssue(first, "scoped")
	issue.Scope = models.IssueScope{RepositoryIDs: []int64{repository}, BaseBranch: "release/1.4"}
	id, err := db.CreateIssue(ctx, issue)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := db.Issue(ctx, id)
	if err != nil || len(stored.Scope.RepositoryIDs) != 1 || stored.Scope.RepositoryIDs[0] != repository || stored.Scope.BaseBranch != "release/1.4" {
		t.Fatalf("stored scope = %+v, %v", stored.Scope, err)
	}

	moved := stored.Issue
	moved.ProjectID = second
	if err := db.UpdateIssue(ctx, moved); !errors.Is(err, store.ErrScopeRepository) {
		t.Fatalf("moving a scoped issue to a project without its repository = %v, want %v", err, store.ErrScopeRepository)
	}
	moved.Scope = models.IssueScope{}
	if err := db.UpdateIssue(ctx, moved); err != nil {
		t.Fatalf("moving an unscoped issue = %v", err)
	}
	stray := newIssue(second, "stray")
	stray.Scope.RepositoryIDs = []int64{repository}
	if _, err := db.CreateIssue(ctx, stray); !errors.Is(err, store.ErrScopeRepository) {
		t.Fatalf("creating an issue scoped to another project's repository = %v", err)
	}
	var raw string
	if err := db.db.QueryRowContext(ctx, `SELECT scope FROM issues WHERE id = ?`, id).Scan(&raw); err != nil || raw != "{}" {
		t.Fatalf("an empty scope is stored as %q, %v", raw, err)
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE issues SET scope = '[]' WHERE id = ?`, id); err == nil {
		t.Fatal("the database accepted a scope that is not a JSON object")
	}
}

func TestUnlinkingAScopedRepositoryLeavesTheIssueEditable(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	saved := api.Project{Project: models.Project{Name: "ONE", Key: "ONE", DeliveryPolicy: models.DeliveryPolicyKeepIsolated},
		Repositories: []models.Repository{{Name: "api", LocalPath: "/work/api"}, {Name: "web", LocalPath: "/work/web"}}}
	first, err := db.SaveProject(ctx, saved)
	if err != nil {
		t.Fatal(err)
	}
	project, err := db.Project(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	api0, web := project.Repositories[0], project.Repositories[1]
	issue := newIssue(first, "scoped to api")
	issue.Scope.RepositoryIDs = []int64{api0.ID}
	id, err := db.CreateIssue(ctx, issue)
	if err != nil {
		t.Fatal(err)
	}

	project.Repositories = []models.Repository{web}
	if _, err := db.SaveProject(ctx, project); err != nil {
		t.Fatalf("unlink api: %v", err)
	}
	stored, err := db.Issue(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	edit := stored.Issue
	edit.Title = "renamed after api was unlinked"
	if err := db.UpdateIssue(ctx, edit); err != nil {
		t.Fatalf("editing the title of an issue whose repository was unlinked = %v", err)
	}
	stored, err = db.Issue(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	edit = stored.Issue
	edit.Scope.RepositoryIDs = append(edit.Scope.RepositoryIDs, api0.ID+1000)
	if err := db.UpdateIssue(ctx, edit); !errors.Is(err, store.ErrScopeRepository) {
		t.Fatalf("adding a repository the project does not link = %v, want %v", err, store.ErrScopeRepository)
	}
	edit.Scope.RepositoryIDs = []int64{web.ID}
	if err := db.UpdateIssue(ctx, edit); err != nil {
		t.Fatalf("choosing a linked repository again = %v", err)
	}
}

func TestAnIssueKeepsItsContextUntilAnEditReplacesIt(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project, other := seedProject(t, db, "CTX"), seedProject(t, db, "CTY")
	issue := newIssue(project, "listed")
	issue.Scope.Context = &models.ContextManifest{Version: 1, Entries: []models.ContextEntry{{Kind: models.ContextKindDocument, Ref: "CTX-DOC-1@r1", Reason: "Limits"}}}
	id, err := db.CreateIssue(ctx, issue)
	if err != nil {
		t.Fatal(err)
	}
	edit := func(change func(*models.Issue)) *models.ContextManifest {
		t.Helper()
		current, err := db.Issue(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		change(&current.Issue)
		if err := db.UpdateIssue(ctx, current.Issue); err != nil {
			t.Fatal(err)
		}
		if current, err = db.Issue(ctx, id); err != nil {
			t.Fatal(err)
		}
		return current.Scope.Context
	}
	without := func(issue *models.Issue) { issue.Scope = models.IssueScope{} }
	if kept := edit(without); kept == nil || len(kept.Entries) != 1 || kept.Entries[0].Ref != "CTX-DOC-1@r1" {
		t.Fatalf("an edit that knows no manifest left %+v", kept)
	}
	if kept := edit(func(issue *models.Issue) { issue.Scope.Context = &models.ContextManifest{Version: 1} }); kept != nil {
		t.Fatalf("an empty manifest left %+v", kept)
	}
	edit(func(issue *models.Issue) {
		issue.Scope.Context = &models.ContextManifest{Version: 1, Entries: []models.ContextEntry{{Ref: "CTX-DOC-2@r1"}}}
	})
	moved := edit(func(issue *models.Issue) {
		without(issue)
		issue.ProjectID = other
	})
	if moved != nil {
		t.Fatalf("the manifest of another project moved along: %+v", moved)
	}
}
