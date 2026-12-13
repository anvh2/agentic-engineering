package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// WorkingIssues reads authoritative columns and assembles comments in the
// same read query. Migration 005 retained the legacy project references when
// its original catalog was unavailable.
func (s *Store) WorkingIssues(ctx context.Context) ([]workmodel.Issue, error) {
	return s.readWorkingIssues(ctx, "")
}

func (s *Store) WorkingIssue(ctx context.Context, uid string) (workmodel.Issue, error) {
	if uid == "" {
		return workmodel.Issue{}, store.ErrMissing
	}
	result, err := s.readWorkingIssues(ctx, uid)
	if err != nil {
		return workmodel.Issue{}, err
	}
	if len(result) == 0 {
		return workmodel.Issue{}, store.ErrMissing
	}
	return result[0], nil
}

func (s *Store) readWorkingIssues(ctx context.Context, uid string) ([]workmodel.Issue, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.uid, i.issue_key,
		coalesce(p.uid, ''),
		i.title, i.description,
		coalesce(a.uid, ''),
		coalesce(r.uid, ''),
		coalesce(repo.uid, ''),
		i.priority, i.status, i.created_at, i.revision, i.workspace_policy, i.commit_policy,
		(SELECT json_group_array(json_object('id', coalesce(request_uid, ''), 'body', body, 'at', created_at))
		 FROM (SELECT request_uid, body, created_at FROM issue_comments WHERE issue_id = i.id ORDER BY seq)),
		(SELECT json_group_array(json_object('reason', summary, 'at', created_at))
		 FROM (SELECT summary, created_at FROM issue_activities WHERE issue_id = i.id AND kind = ? ORDER BY seq)),
		(SELECT json_group_array(json_object('kind', kind, 'actor', actor, 'summary', summary, 'at', created_at))
		 FROM (SELECT kind, actor, summary, created_at FROM issue_activities WHERE issue_id = i.id AND kind IN (?, ?) ORDER BY seq))
		FROM issues i LEFT JOIN agents a ON a.id = i.assignee_id LEFT JOIN agents r ON r.id = i.reviewer_id
		LEFT JOIN projects p ON p.id = i.project_id LEFT JOIN repositories repo ON repo.id = i.repository_id
		WHERE ? = '' OR i.uid = ? ORDER BY i.id`, completedManually, statusChanged, completedManually, uid, uid)
	if err != nil {
		return nil, err
	}
	issues := []workmodel.Issue{}
	for rows.Next() {
		var (
			issue                          workmodel.Issue
			comments, completions, history string
		)
		err := rows.Scan(&issue.ID, &issue.IssueKey, &issue.Project, &issue.Title, &issue.Description,
			&issue.Assignee, &issue.Reviewer, &issue.Repository, &issue.Priority, &issue.Status, &issue.CreatedAt, &issue.Revision, &issue.WorkspacePolicy, &issue.CommitPolicy, &comments, &completions, &history)
		if err != nil {
			return nil, finishRows(rows, "close Working issue rows", err)
		}
		if err := json.Unmarshal([]byte(comments), &issue.Comments); err != nil {
			return nil, finishRows(rows, "close Working issue rows", err)
		}
		if err := json.Unmarshal([]byte(completions), &issue.Completions); err != nil {
			return nil, finishRows(rows, "close Working issue rows", err)
		}
		if issue.History, err = statusHistory(history); err != nil {
			return nil, finishRows(rows, "close Working issue rows", err)
		}
		issues = append(issues, issue)
	}
	if err := finishRows(rows, "close Working issue rows", rows.Err()); err != nil {
		return nil, err
	}
	return issues, nil
}

func (s *Store) SaveWorkingIssue(ctx context.Context, issue workmodel.Issue) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		return writeWorkingIssue(ctx, tx, issue)
	})
}

func writeWorkingIssue(ctx context.Context, tx *sql.Tx, issue workmodel.Issue) error {
	db := bind(tx)
	// A new issue has no row, so its current revision is zero.
	var current workmodel.IssueRow
	err := workmodel.NewIssueRowQuerySet(ctx, db).UIDEq(issue.ID).One(&current)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if current.Revision != issue.Revision {
		return store.ErrStale
	}
	id, status := current.ID, current.Status
	// Reject dangling relationships instead of recording a JSON-only value that
	// disagrees with the authoritative foreign-key columns.
	project, repository, err := issueProject(ctx, db, issue)
	if err != nil {
		return err
	}
	if id == 0 {
		if err := assignIssueKey(ctx, tx, &issue); err != nil {
			return err
		}
	}
	if issue.CreatedAt == "" {
		issue.CreatedAt = utcNow()
	}
	record, err := json.Marshal(issue)
	if err != nil {
		return err
	}
	if id == 0 {
		return insertWorkingIssue(ctx, tx, issue, string(record), project, repository)
	}
	if !status.Allows(issue.Status) {
		return store.ErrStale
	}
	if status == workmodel.Done && issue.Status == workmodel.Todo {
		// Reopening changes only lifecycle; preserve the accepted execution and history.
		// An execution that was not accepted is Done only through a recorded manual completion.
		var pending bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM executions e WHERE e.issue_id = ? AND e.phase <> 'ACCEPTED'
			AND NOT (e.phase IN ('FAILED', 'STOPPED', 'INTERRUPTED') AND EXISTS(SELECT 1 FROM issue_activities a WHERE a.issue_id = e.issue_id AND a.kind = ?)))`,
			id, completedManually).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return store.ErrStale
		}
		return updateIssueLifecycle(ctx, tx, id, status, workmodel.Todo, workmodel.ActorDirector)
	}
	if status == workmodel.InReview || status == workmodel.Done ||
		issue.Status == workmodel.InReview || issue.Status == workmodel.Done {
		return store.ErrStale
	}
	assignee, reviewer, err := issueAgents(ctx, db, issue)
	if err != nil {
		return err
	}
	// The key of an issue never changes once it has one.
	key := current.IssueKey
	if key == "" {
		key = issue.IssueKey
	}
	err = workmodel.NewIssueRowQuerySet(ctx, db).IDEq(id).GetUpdater().
		SetTitle(issue.Title).SetDescription(issue.Description).SetProjectID(&project).
		SetRepositoryID(repository).SetAssigneeID(assignee).SetReviewerID(reviewer).
		SetPriority(issue.Priority).SetStatus(issue.Status).SetIssueKey(key).SetRevision(current.Revision + 1).
		SetUpdatedAt(utcNow()).SetRecord(string(record)).SetWorkspacePolicy(issue.WorkspacePolicy).
		SetCommitPolicy(issue.CommitPolicy).Update()
	if err != nil {
		return err
	}
	if status == issue.Status {
		return nil
	}
	return insertActivity(ctx, tx, id, workmodel.ActorDirector, statusChanged, string(status)+statusArrow+string(issue.Status))
}

// Activity kinds of the status history. A status change's summary is
// "BEFORE -> AFTER"; a manual completion's is the Director's reason, possibly
// empty, and it directly precedes the status change it explains.
const (
	statusChanged     = "STATUS_CHANGED"
	completedManually = "COMPLETED_MANUALLY"
	statusArrow       = " -> "
)

// statusHistory reads the status changes of one issue, in order, from the
// activity rows of both kinds.
func statusHistory(rows string) ([]workmodel.StatusChange, error) {
	var activities []struct {
		Kind, Actor, Summary, At string
	}
	if err := json.Unmarshal([]byte(rows), &activities); err != nil {
		return nil, err
	}
	var (
		history []workmodel.StatusChange
		reason  *string
	)
	for _, a := range activities {
		if a.Kind == completedManually {
			reason = &a.Summary
			continue
		}
		from, to, ok := strings.Cut(a.Summary, statusArrow)
		change := workmodel.StatusChange{
			From:  workmodel.Status(from),
			To:    workmodel.Status(to),
			Actor: a.Actor,
			At:    a.At,
		}
		if reason != nil {
			change.Override, change.Reason = true, *reason
		}
		reason = nil
		// Rows written before actors were distinguished name the Director for
		// every change. Only the runtime moves an issue into or out of In Review,
		// or to Done without an override: a board save refuses both.
		if !change.Override && (change.From == workmodel.InReview || change.To == workmodel.InReview || change.To == workmodel.Done) {
			change.Actor = workmodel.ActorRuntime
		}
		// The history is shown, not enforced: a row this code did not write
		// is left out rather than failing the board.
		if ok && change.From.Valid() && change.To.Valid() {
			history = append(history, change)
		}
	}
	return history, nil
}

// CompleteIssueManually is the Director's override that moves an issue to Done
// from any other status. It is refused while a turn or an acceptance runs: the
// caller stops the execution first. It writes only the issue and its activity
// history: the execution, reviews, delivery and usage stay as they are.
func (s *Store) CompleteIssueManually(ctx context.Context, uid string, revision int64, reason string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var (
			id, current int64
			status      workmodel.Status
			active      bool
		)
		if err := tx.QueryRowContext(ctx, `SELECT i.id, i.revision, i.status,
			EXISTS(SELECT 1 FROM executions e WHERE e.issue_id = i.id
				AND e.phase NOT IN ('IN_REVIEW', 'ACCEPTED', 'FAILED', 'STOPPED', 'INTERRUPTED'))
			FROM issues i WHERE i.uid = ?`, uid).Scan(&id, &current, &status, &active); err != nil {
			return missing(err)
		}
		if current != revision || active || status == workmodel.Done {
			return store.ErrStale
		}
		if err := insertActivity(ctx, tx, id, workmodel.ActorDirector, completedManually, reason); err != nil {
			return err
		}
		return updateIssueLifecycle(ctx, tx, id, status, workmodel.Done, workmodel.ActorDirector)
	})
}

func assignIssueKey(ctx context.Context, tx *sql.Tx, issue *workmodel.Issue) error {
	prefix := issue.IssueKey + "-"
	var number int64
	err := tx.QueryRowContext(ctx, `SELECT coalesce(max(cast(substr(issue_key, length(?) + 1) AS INTEGER)), 0) + 1
		FROM issues WHERE substr(issue_key, 1, length(?)) = ?`, prefix, prefix, prefix).Scan(&number)
	if err != nil {
		return err
	}
	issue.IssueKey = fmt.Sprintf("%s%02d", prefix, number)
	return nil
}

// issueAgents returns the internal keys of an issue's assignee and reviewer. A
// UID no agent has is stored as unassigned.
func issueAgents(ctx context.Context, db *gorm.DB, issue workmodel.Issue) (assignee, reviewer *int64, err error) {
	keys := make([]*int64, 2)
	for i, uid := range []string{issue.Assignee, issue.Reviewer} {
		if uid == "" {
			continue
		}
		id, err := agentKey(ctx, db, uid)
		if errors.Is(err, store.ErrMissing) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		keys[i] = &id
	}
	return keys[0], keys[1], nil
}

// issueProject resolves the project and the optional repository an issue names
// to their keys. The project must exist and the repository must be linked to it.
func issueProject(ctx context.Context, db *gorm.DB, issue workmodel.Issue) (int64, *int64, error) {
	var project projectmodel.ProjectRecord
	err := projectmodel.NewProjectRecordQuerySet(ctx, db).UIDEq(issue.Project).One(&project)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil, store.ErrMissing
	}
	if err != nil {
		return 0, nil, err
	}
	if issue.Repository == "" {
		return project.ID, nil, nil
	}
	var repository projectmodel.RepositoryRecord
	err = projectmodel.NewRepositoryRecordQuerySet(ctx, db).UIDEq(issue.Repository).One(&repository)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil, store.ErrStale
	}
	if err != nil {
		return 0, nil, err
	}
	links, err := projectmodel.NewRepositoryLinkQuerySet(ctx, db).ProjectIDEq(project.ID).RepositoryIDEq(repository.ID).Count()
	if err != nil {
		return 0, nil, err
	}
	if links == 0 {
		return 0, nil, store.ErrStale
	}
	return project.ID, &repository.ID, nil
}

func insertWorkingIssue(ctx context.Context, tx *sql.Tx, issue workmodel.Issue, record string, project int64, repository *int64) error {
	db := bind(tx)
	assignee, reviewer, err := issueAgents(ctx, db, issue)
	if err != nil {
		return err
	}
	row := workmodel.IssueRow{
		UID:             issue.ID,
		IssueKey:        issue.IssueKey,
		ProjectID:       &project,
		Title:           issue.Title,
		Description:     issue.Description,
		AssigneeID:      assignee,
		ReviewerID:      reviewer,
		RepositoryID:    repository,
		Priority:        issue.Priority,
		Status:          issue.Status,
		CreatedAt:       issue.CreatedAt,
		UpdatedAt:       utcNow(),
		Record:          record,
		WorkspacePolicy: issue.WorkspacePolicy,
		CommitPolicy:    issue.CommitPolicy,
	}
	// A new issue takes the table's first revision.
	if err := row.Create(db.WithContext(ctx).Omit("revision")); err != nil {
		return err
	}
	return insertActivity(ctx, tx, row.ID, workmodel.ActorDirector, "CREATED", "Issue created")
}

func insertActivity(ctx context.Context, tx *sql.Tx, id int64, actor, kind, summary string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO issue_activities(issue_id, seq, kind, actor, summary, created_at)
		VALUES (?, (SELECT coalesce(max(seq), 0) + 1 FROM issue_activities WHERE issue_id = ?), ?, ?, ?, ?)`,
		id, id, kind, actor, summary, utcNow())
	return err
}

func (s *Store) AppendIssueComment(ctx context.Context, uid string, comment workmodel.Comment) (workmodel.Comment, error) {
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var issue workmodel.IssueRow
		if err := workmodel.NewIssueRowQuerySet(ctx, db).UIDEq(uid).One(&issue); err != nil {
			return missing(err)
		}
		id := issue.ID
		at := utcNow()
		result, err := tx.ExecContext(ctx, `INSERT INTO issue_comments(issue_id, seq, body, created_at, request_uid)
			VALUES (?, (SELECT coalesce(max(seq), 0) + 1 FROM issue_comments WHERE issue_id = ?), ?, ?, ?)
			ON CONFLICT(issue_id, request_uid) WHERE request_uid IS NOT NULL DO NOTHING`,
			id, id, comment.Body, at, comment.ID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 1 {
			comment.At = at
			return insertActivity(ctx, tx, id, workmodel.ActorDirector, "COMMENTED", "Director posted a comment")
		}
		var existing workmodel.IssueCommentRow
		err = workmodel.NewIssueCommentRowQuerySet(ctx, db).IssueIDEq(id).RequestUIDEq(comment.ID).One(&existing)
		if err != nil {
			return fmt.Errorf("read existing comment: %w", err)
		}
		comment.At = existing.CreatedAt
		if existing.Body != strings.TrimSpace(comment.Body) {
			return store.ErrStale
		}
		return nil
	})
	return comment, err
}
