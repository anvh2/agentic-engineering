package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	api "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var issueTransitions = map[models.IssueStatus][]models.IssueStatus{
	models.IssueStatusBacklog:    {models.IssueStatusTodo},
	models.IssueStatusTodo:       {models.IssueStatusBacklog, models.IssueStatusInProgress},
	models.IssueStatusInProgress: {models.IssueStatusTodo, models.IssueStatusInReview},
	models.IssueStatusInReview:   {models.IssueStatusInProgress, models.IssueStatusDone},
	models.IssueStatusDone:       {models.IssueStatusTodo},
}

var issueColumns = []string{"project_id", "assignee_id", "reviewer_id", "title", "description", "priority", "status", "workspace_policy", "commit_policy", "scope", "version", "updated_at"}

func (s *Store) Issue(ctx context.Context, id int64) (api.Issue, error) {
	issues, err := s.issues(ctx, models.NewIssueQuerySet(ctx, s.orm).IDEq(id))
	if err != nil {
		return api.Issue{}, err
	}
	if len(issues) == 0 {
		return api.Issue{}, store.ErrMissing
	}
	return issues[0], nil
}

func (s *Store) Issues(ctx context.Context) ([]api.Issue, error) {
	return s.issues(ctx, models.NewIssueQuerySet(ctx, s.orm))
}

func (s *Store) issues(ctx context.Context, query models.IssueQuerySet) ([]api.Issue, error) {
	var rows []models.Issue
	if err := query.OrderAscByID().All(&rows); err != nil {
		return nil, err
	}
	result := make([]api.Issue, len(rows))
	index := make(map[int64]int, len(rows))
	ids := make([]int64, len(rows))
	for i, row := range rows {
		result[i] = api.Issue{Issue: row, Comments: []models.IssueComment{}, Activities: []models.IssueActivity{}}
		index[row.ID] = i
		ids[i] = row.ID
	}
	if len(ids) == 0 {
		return result, nil
	}
	var comments []models.IssueComment
	if err := models.NewIssueCommentQuerySet(ctx, s.orm).IssueIDIn(ids...).OrderAscByID().All(&comments); err != nil {
		return nil, err
	}
	for _, comment := range comments {
		result[index[comment.IssueID]].Comments = append(result[index[comment.IssueID]].Comments, comment)
	}
	var activities []models.IssueActivity
	if err := models.NewIssueActivityQuerySet(ctx, s.orm).IssueIDIn(ids...).OrderAscByID().All(&activities); err != nil {
		return nil, err
	}
	for _, activity := range activities {
		result[index[activity.IssueID]].Activities = append(result[index[activity.IssueID]].Activities, activity)
	}
	return result, nil
}

func (s *Store) CreateIssue(ctx context.Context, issue models.Issue) (int64, error) {
	var created int64
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var project models.Project
		if err := models.NewProjectQuerySet(ctx, db).IDEq(issue.ProjectID).One(&project); err != nil {
			return missing(err)
		}
		if err := requireAgents(ctx, db, issue.AssigneeID, issue.ReviewerID); err != nil {
			return err
		}
		if err := requireScope(ctx, db, issue.ProjectID, issue.Scope); err != nil {
			return err
		}
		var number int64
		prefix := project.Key + "-"
		err := tx.QueryRowContext(ctx, `SELECT coalesce(max(cast(substr(key, length(?) + 1) AS INTEGER)), 0) + 1
			FROM issues WHERE substr(key, 1, length(?)) = ?`, prefix, prefix, prefix).Scan(&number)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		issue.ID, issue.Key, issue.Version = 0, fmt.Sprintf("%s%d", prefix, number), 1
		issue.CreatedAt, issue.UpdatedAt = now, now
		// Only PlanIssue authorizes an issue and gives it dependencies.
		issue.ApprovalID, issue.DependsOn = nil, []int64{}
		issue.Scope.Context = keptContext(issue.Scope.Context, nil)
		if err := issue.Create(db.WithContext(ctx)); err != nil {
			return err
		}
		created = issue.ID
		if issue.ObjectiveID != nil {
			by := objectiveapi.By{Name: documentapi.OwnerAuthor, Actor: models.ActorFrom(ctx)}
			member := models.ObjectiveMember{IssueID: issue.ID, Key: issue.Key}
			if err := moveMember(ctx, db, issue.ProjectID, 0, *issue.ObjectiveID, by, member, now); err != nil {
				return err
			}
		}
		return insertActivity(ctx, db, created, models.ActorFrom(ctx), models.IssueActivityKindCreated, models.IssueActivityMetadata{})
	})
	return created, err
}

func (s *Store) UpdateIssue(ctx context.Context, issue models.Issue) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var current models.Issue
		if err := models.NewIssueQuerySet(ctx, db).IDEq(issue.ID).One(&current); err != nil {
			return missing(err)
		}
		if current.Version != issue.Version || !allowsIssueStatus(current.Status, issue.Status) {
			return store.ErrStale
		}
		if current.Status == models.IssueStatusDone && issue.Status == models.IssueStatusTodo {
			pending, err := pendingExecution(ctx, tx, current.ID)
			if err != nil {
				return err
			}
			if pending {
				return store.ErrStale
			}
			return updateIssueLifecycle(ctx, db, current.ID, current.Status, models.IssueStatusTodo, models.ActorFrom(ctx), false, "")
		}
		if current.Status != issue.Status && (leavesRuntimeOwnership(current.Status) || leavesRuntimeOwnership(issue.Status)) {
			return store.ErrStale
		}
		if err := requireAgents(ctx, db, issue.AssigneeID, issue.ReviewerID); err != nil {
			return err
		}
		if issue.ProjectID != current.ProjectID {
			// An objective belongs to one project; the issue leaves it first.
			if current.ObjectiveID != nil {
				return store.ErrObjectiveOwned
			}
			count, err := models.NewProjectQuerySet(ctx, db).IDEq(issue.ProjectID).Count()
			if err != nil {
				return err
			}
			if count == 0 {
				return store.ErrMissing
			}
		}
		moved := issue.ProjectID != current.ProjectID
		current.ProjectID, current.AssigneeID, current.ReviewerID = issue.ProjectID, issue.AssigneeID, issue.ReviewerID
		current.Title, current.Description, current.Priority = issue.Title, issue.Description, issue.Priority
		check := issue.Scope
		if !moved {
			// A repository unlinked after it was chosen must not lock every
			// later edit of the issue (a title, a status): only repositories
			// newly chosen here are checked, and start names the stale one.
			check.RepositoryIDs = slices.DeleteFunc(slices.Clone(issue.Scope.RepositoryIDs), func(id int64) bool {
				return slices.Contains(current.Scope.RepositoryIDs, id)
			})
		}
		if err := requireScope(ctx, db, current.ProjectID, check); err != nil {
			return err
		}
		listed := current.Scope.Context
		if moved {
			listed = nil // its references are of the project the issue leaves
		}
		current.WorkspacePolicy, current.CommitPolicy, current.Scope = issue.WorkspacePolicy, issue.CommitPolicy, issue.Scope
		current.Scope.Context = keptContext(issue.Scope.Context, listed)
		previous := current.Status
		current.Status, current.Version, current.UpdatedAt = issue.Status, current.Version+1, time.Now().UTC()
		if err := writeIssue(ctx, db, current, issue.Version); err != nil {
			return err
		}
		if previous == current.Status {
			return nil
		}
		metadata := models.IssueActivityMetadata{From: previous, To: current.Status}
		return insertActivity(ctx, db, current.ID, models.ActorFrom(ctx), models.IssueActivityKindStatusChanged, metadata)
	})
}

func (s *Store) CompleteIssueManually(ctx context.Context, id, version int64, reason string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var issue models.Issue
		if err := models.NewIssueQuerySet(ctx, db).IDEq(id).One(&issue); err != nil {
			return missing(err)
		}
		var active bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM executions WHERE issue_id = ?
			AND phase NOT IN ('IN_REVIEW', 'ACCEPTED', 'FAILED', 'STOPPED', 'INTERRUPTED', 'CANCELLED'))`, id).Scan(&active)
		if err != nil {
			return err
		}
		if issue.Version != version || active || issue.Status == models.IssueStatusDone {
			return store.ErrStale
		}
		return updateIssueLifecycle(ctx, db, id, issue.Status, models.IssueStatusDone, models.ActorHuman, true, reason)
	})
}

func (s *Store) AddIssueComment(ctx context.Context, issueID int64, comment models.IssueComment) (models.IssueComment, error) {
	var saved models.IssueComment
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		if err := models.NewIssueQuerySet(ctx, db).IDEq(issueID).One(&models.Issue{}); err != nil {
			return missing(err)
		}
		if comment.Key != nil {
			var existing models.IssueComment
			err := models.NewIssueCommentQuerySet(ctx, db).IssueIDEq(issueID).KeyEq(*comment.Key).One(&existing)
			if err == nil {
				saved = existing
				if existing.Content != strings.TrimSpace(comment.Content) {
					return store.ErrStale
				}
				return nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		comment.ID, comment.IssueID, comment.CreatedAt = 0, issueID, time.Now().UTC()
		if err := comment.Create(db.WithContext(ctx)); err != nil {
			return err
		}
		saved = comment
		return insertActivity(ctx, db, issueID, comment.Actor, models.IssueActivityKindCommented, models.IssueActivityMetadata{})
	})
	return saved, err
}

func updateIssueLifecycle(ctx context.Context, db *gorm.DB, id int64, before, after models.IssueStatus, actor models.Actor, override bool, reason string) error {
	if override {
		manual := models.IssueActivityMetadata{Reason: reason}
		if err := insertActivity(ctx, db, id, actor, models.IssueActivityKindCompletedManually, manual); err != nil {
			return err
		}
	}
	result := db.WithContext(ctx).Model(&models.Issue{}).Where("id = ? AND status = ?", id, before).
		Updates(map[string]any{"status": after, "version": gorm.Expr("version + 1"), "updated_at": time.Now().UTC()})
	if err := singleUpdate(result.RowsAffected, result.Error); err != nil {
		return err
	}
	metadata := models.IssueActivityMetadata{From: before, To: after, Override: override, Reason: reason}
	return insertActivity(ctx, db, id, actor, models.IssueActivityKindStatusChanged, metadata)
}

func writeIssue(ctx context.Context, db *gorm.DB, issue models.Issue, version int64) error {
	result := db.WithContext(ctx).Model(&issue).Where("version = ?", version).Select(issueColumns).Updates(&issue)
	return singleUpdate(result.RowsAffected, result.Error)
}

func insertActivity(ctx context.Context, db *gorm.DB, issueID int64, actor models.Actor, kind models.IssueActivityKind, metadata models.IssueActivityMetadata) error {
	activity := models.IssueActivity{
		IssueID:   issueID,
		Kind:      kind,
		Actor:     actor,
		Metadata:  metadata,
		CreatedAt: time.Now().UTC(),
	}
	return activity.Create(db.WithContext(ctx))
}

// requireScope refuses an issue scope that names a repository its project
// does not link, so an execution never starts on a repository chosen for
// another project.
func requireScope(ctx context.Context, db *gorm.DB, projectID int64, scope models.IssueScope) error {
	if len(scope.RepositoryIDs) == 0 {
		return nil
	}
	count, err := models.NewProjectRepositoryQuerySet(ctx, db).ProjectIDEq(projectID).RepositoryIDIn(scope.RepositoryIDs...).Count()
	if err != nil {
		return err
	}
	if count != int64(len(slices.Compact(slices.Sorted(slices.Values(scope.RepositoryIDs))))) {
		return store.ErrScopeRepository
	}
	return nil
}

// keptContext is the manifest an edit leaves: the stored one when the edit
// brings none, and none when it brings an empty one.
func keptContext(edit, stored *models.ContextManifest) *models.ContextManifest {
	if edit == nil {
		return stored
	}
	if len(edit.Entries) == 0 {
		return nil
	}
	return edit
}

func requireAgents(ctx context.Context, db *gorm.DB, ids ...*int64) error {
	for _, id := range ids {
		if id == nil {
			continue
		}
		count, err := models.NewAgentQuerySet(ctx, db).IDEq(*id).Count()
		if err != nil {
			return err
		}
		if count == 0 {
			return store.ErrStale
		}
	}
	return nil
}

func pendingExecution(ctx context.Context, tx *sql.Tx, issueID int64) (bool, error) {
	var pending bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM executions e WHERE e.issue_id = ?
		AND e.phase NOT IN ('ACCEPTED', 'CANCELLED')
		AND NOT (e.phase IN ('FAILED', 'STOPPED', 'INTERRUPTED') AND EXISTS(
			SELECT 1 FROM issue_activities a WHERE a.issue_id = e.issue_id AND a.kind = 'COMPLETED_MANUALLY')))`, issueID).Scan(&pending)
	return pending, err
}

func allowsIssueStatus(from, to models.IssueStatus) bool {
	return from == to || slices.Contains(issueTransitions[from], to)
}

func leavesRuntimeOwnership(status models.IssueStatus) bool {
	return status == models.IssueStatusInReview || status == models.IssueStatusDone
}
