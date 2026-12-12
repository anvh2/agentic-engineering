package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	working "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// WorkingIssues reads authoritative columns and assembles comments in the
// same read query. Migration 005 retained the legacy project references when
// its original catalog was unavailable.
func (s *Coordination) WorkingIssues(ctx context.Context) ([]working.Issue, error) {
	return s.readWorkingIssues(ctx, "")
}

func (s *Coordination) WorkingIssue(ctx context.Context, uid string) (working.Issue, error) {
	if uid == "" {
		return working.Issue{}, store.ErrMissing
	}
	result, err := s.readWorkingIssues(ctx, uid)
	if err != nil {
		return working.Issue{}, err
	}
	if len(result) == 0 {
		return working.Issue{}, store.ErrMissing
	}
	return result[0], nil
}

func (s *Coordination) readWorkingIssues(ctx context.Context, uid string) ([]working.Issue, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.uid, i.issue_key,
		coalesce(i.project_id, ''),
		i.title, i.description,
		coalesce(a.uid, ''),
		coalesce(r.uid, ''),
		coalesce(i.repository_id, ''),
		i.priority, i.status, i.created_at, i.revision, i.workspace_policy, i.commit_policy,
		(SELECT json_group_array(json_object('id', coalesce(request_uid, ''), 'body', body, 'at', created_at))
		 FROM (SELECT request_uid, body, created_at FROM issue_comments WHERE issue_id = i.id ORDER BY seq)),
		(SELECT json_group_array(json_object('reason', summary, 'at', created_at))
		 FROM (SELECT summary, created_at FROM issue_activities WHERE issue_id = i.id AND kind = ? ORDER BY seq)),
		(SELECT json_group_array(json_object('kind', kind, 'actor', actor, 'summary', summary, 'at', created_at))
		 FROM (SELECT kind, actor, summary, created_at FROM issue_activities WHERE issue_id = i.id AND kind IN (?, ?) ORDER BY seq))
		FROM issues i LEFT JOIN agents a ON a.id = i.assignee_id LEFT JOIN agents r ON r.id = i.reviewer_id
		WHERE ? = '' OR i.uid = ? ORDER BY i.id`, completedManually, statusChanged, completedManually, uid, uid)
	if err != nil {
		return nil, err
	}
	issues := []working.Issue{}
	for rows.Next() {
		var (
			issue                          working.Issue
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

// ImportWorkingIssues keeps existing server records, including newer edits.
// The browser retains the original records for recovery.
func (s *Coordination) ImportWorkingIssues(ctx context.Context, issues []working.Issue) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO desktop_imports(source, imported_at)
			VALUES ('WORKING_ISSUES', ?) ON CONFLICT(source) DO NOTHING`, utcNow())
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		for _, issue := range issues {
			if err := writeWorkingIssue(ctx, tx, issue, true); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Coordination) SaveWorkingIssue(ctx context.Context, issue working.Issue) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		return writeWorkingIssue(ctx, tx, issue, false)
	})
}

func writeWorkingIssue(ctx context.Context, tx *sql.Tx, issue working.Issue, importing bool) error {
	var (
		id, revision int64
		status       working.Status
	)
	err := tx.QueryRowContext(ctx, "SELECT id, revision, status FROM issues WHERE uid = ?", issue.ID).Scan(&id, &revision, &status)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if id != 0 && importing {
		return nil
	}
	if revision != issue.Revision {
		return store.ErrStale
	}
	// Reject dangling relationships instead of recording a JSON-only value that
	// disagrees with the authoritative foreign-key columns.
	var projectExists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM working_projects WHERE project_id = ?)", issue.Project).Scan(&projectExists); err != nil {
		return err
	}
	if !projectExists && !importing {
		return store.ErrMissing
	}
	if issue.Repository != "" && !importing {
		var repositoryLinked bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_repositories
			WHERE project_id = ? AND repository_id = ?)`, issue.Project, issue.Repository).Scan(&repositoryLinked); err != nil {
			return err
		}
		if !repositoryLinked {
			return store.ErrStale
		}
	}
	if id == 0 && !importing {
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
		return insertWorkingIssue(ctx, tx, issue, string(record), importing)
	}
	if !status.Allows(issue.Status) {
		return store.ErrStale
	}
	if status == working.Done && issue.Status == working.Todo {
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
		return updateIssueLifecycle(ctx, tx, id, status, working.Todo, working.ActorDirector)
	}
	if status == working.InReview || status == working.Done ||
		issue.Status == working.InReview || issue.Status == working.Done {
		return store.ErrStale
	}
	_, err = tx.ExecContext(ctx, `UPDATE issues SET title = ?, description = ?,
		project_id = (SELECT id FROM projects WHERE id = ?),
		repository_id = CASE WHEN ? = '' THEN NULL
			ELSE (SELECT id FROM repositories WHERE id = ?) END,
		assignee_id = (SELECT id FROM agents WHERE uid = ?), reviewer_id = (SELECT id FROM agents WHERE uid = ?),
		priority = ?, status = ?, issue_key = CASE WHEN issue_key = '' THEN ? ELSE issue_key END,
		revision = revision + 1, updated_at = ?, record = ?, workspace_policy = ?, commit_policy = ? WHERE id = ?`,
		issue.Title, issue.Description, issue.Project, issue.Repository, issue.Repository, issue.Assignee, issue.Reviewer,
		issue.Priority, issue.Status, issue.IssueKey, utcNow(), string(record), issue.WorkspacePolicy, issue.CommitPolicy, id)
	if err != nil {
		return err
	}
	if status == issue.Status {
		return nil
	}
	return insertActivity(ctx, tx, id, working.ActorDirector, statusChanged, string(status)+statusArrow+string(issue.Status))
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
func statusHistory(rows string) ([]working.StatusChange, error) {
	var activities []struct {
		Kind, Actor, Summary, At string
	}
	if err := json.Unmarshal([]byte(rows), &activities); err != nil {
		return nil, err
	}
	var (
		history []working.StatusChange
		reason  *string
	)
	for _, a := range activities {
		if a.Kind == completedManually {
			reason = &a.Summary
			continue
		}
		from, to, ok := strings.Cut(a.Summary, statusArrow)
		change := working.StatusChange{From: working.Status(from), To: working.Status(to), Actor: a.Actor, At: a.At}
		if reason != nil {
			change.Override, change.Reason = true, *reason
		}
		reason = nil
		// Rows written before actors were distinguished name the Director for
		// every change. Only the runtime moves an issue into or out of In Review,
		// or to Done without an override: a board save refuses both.
		if !change.Override && (change.From == working.InReview || change.To == working.InReview || change.To == working.Done) {
			change.Actor = working.ActorRuntime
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
func (s *Coordination) CompleteIssueManually(ctx context.Context, uid string, revision int64, reason string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var (
			id, current int64
			status      working.Status
			active      bool
		)
		if err := tx.QueryRowContext(ctx, `SELECT i.id, i.revision, i.status,
			EXISTS(SELECT 1 FROM executions e WHERE e.issue_id = i.id
				AND e.phase NOT IN ('IN_REVIEW', 'ACCEPTED', 'FAILED', 'STOPPED', 'INTERRUPTED'))
			FROM issues i WHERE i.uid = ?`, uid).Scan(&id, &current, &status, &active); err != nil {
			return missing(err)
		}
		if current != revision || active || status == working.Done {
			return store.ErrStale
		}
		if err := insertActivity(ctx, tx, id, working.ActorDirector, completedManually, reason); err != nil {
			return err
		}
		return updateIssueLifecycle(ctx, tx, id, status, working.Done, working.ActorDirector)
	})
}

func assignIssueKey(ctx context.Context, tx *sql.Tx, issue *working.Issue) error {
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

func insertWorkingIssue(ctx context.Context, tx *sql.Tx, issue working.Issue, record string, importing bool) error {
	result, err := tx.ExecContext(ctx, `INSERT INTO issues(
		uid, issue_key, project_id, title, description,
		assignee_id, reviewer_id, repository_id, priority, status, created_at, updated_at, record, workspace_policy, commit_policy)
		VALUES (?, ?, (SELECT id FROM projects WHERE id = ?), ?, ?,
			(SELECT id FROM agents WHERE uid = ?), (SELECT id FROM agents WHERE uid = ?),
			(SELECT id FROM repositories WHERE id = ?), ?, ?, ?, ?, ?, ?, ?)`,
		issue.ID, issue.IssueKey, issue.Project, issue.Title, issue.Description,
		issue.Assignee, issue.Reviewer, issue.Repository, issue.Priority, issue.Status, issue.CreatedAt, utcNow(), record, issue.WorkspacePolicy, issue.CommitPolicy)
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	if importing {
		for i, comment := range issue.Comments {
			if comment.At == "" {
				comment.At = issue.CreatedAt
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO issue_comments(issue_id, seq, body, created_at)
				VALUES (?, ?, ?, ?)`, id, i+1, comment.Body, comment.At); err != nil {
				return err
			}
		}
	}
	return insertActivity(ctx, tx, id, working.ActorDirector, "CREATED", "Issue created")
}

func insertActivity(ctx context.Context, tx *sql.Tx, id int64, actor, kind, summary string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO issue_activities(issue_id, seq, kind, actor, summary, created_at)
		VALUES (?, (SELECT coalesce(max(seq), 0) + 1 FROM issue_activities WHERE issue_id = ?), ?, ?, ?, ?)`,
		id, id, kind, actor, summary, utcNow())
	return err
}

func (s *Coordination) AppendIssueComment(ctx context.Context, uid string, comment working.Comment) (working.Comment, error) {
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var id int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM issues WHERE uid = ?", uid).Scan(&id); err != nil {
			return missing(err)
		}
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
			return insertActivity(ctx, tx, id, working.ActorDirector, "COMMENTED", "Director posted a comment")
		}
		var existing string
		err = tx.QueryRowContext(ctx, "SELECT body, created_at FROM issue_comments WHERE issue_id = ? AND request_uid = ?", id, comment.ID).
			Scan(&existing, &comment.At)
		if err != nil {
			return fmt.Errorf("read existing comment: %w", err)
		}
		if existing != strings.TrimSpace(comment.Body) {
			return store.ErrStale
		}
		return nil
	})
	return comment, err
}
