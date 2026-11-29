package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrDesktopConflict   = errors.New("desktop record conflicts with an existing version")
	ErrDesktopNotFound   = errors.New("desktop record not found")
	ErrInvalidTransition = errors.New("invalid issue status transition")
)

// DesktopStore is the SQLite adapter for the desktop Team and Working records.
// Connection lifetime is owned by the application, not by this adapter.
type DesktopStore struct {
	db *sql.DB
}

func NewDesktopStore(db *sql.DB) *DesktopStore {
	return &DesktopStore{db: db}
}

type agentProfile struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Username      string   `json:"username"`
	Role          string   `json:"role"`
	Harness       string   `json:"harness"`
	Model         string   `json:"model"`
	KnowledgeRoot string   `json:"knowledgeRoot"`
	Languages     []string `json:"languages"`
	Assigned      []string `json:"assigned"`
}

type desktopComment struct {
	Body string `json:"body"`
	At   string `json:"at"`
}

type issueRecord struct {
	ID          string           `json:"id"`
	IssueKey    string           `json:"issueKey"`
	Project     string           `json:"project"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Criteria    string           `json:"criteria"`
	Assignee    string           `json:"assignee"`
	Reviewer    string           `json:"reviewer"`
	Repository  string           `json:"repository"`
	Priority    string           `json:"priority"`
	Status      string           `json:"status"`
	CreatedAt   string           `json:"createdAt"`
	Comments    []desktopComment `json:"comments"`
}

func utcNow() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

// ReplaceAgents validates all profiles before replacing the canonical Team in
// one transaction. An error preserves the previous complete registry.
func (s *DesktopStore) ReplaceAgents(ctx context.Context, profiles map[string]json.RawMessage) (err error) {
	type row struct {
		agentProfile
		config    string
		languages string
		assigned  string
	}
	all := make([]row, 0, len(profiles))
	for id, raw := range profiles {
		var p agentProfile
		if err := json.Unmarshal(raw, &p); err != nil {
			return fmt.Errorf("decode agent %q: %w", id, err)
		}
		if !validUID(id) || p.ID != id || strings.TrimSpace(p.Name) == "" || p.Username == "" || p.Role == "" || p.Harness == "" {
			return fmt.Errorf("invalid agent profile %q", id)
		}
		languages, err := json.Marshal(p.Languages)
		if err != nil {
			return err
		}
		assigned, err := json.Marshal(p.Assigned)
		if err != nil {
			return err
		}
		all = append(all, row{p, string(raw), string(languages), string(assigned)})
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { err = rollbackOnReturn(tx, err) }()
	if _, err := tx.ExecContext(ctx, "UPDATE agents SET status = 'INACTIVE'"); err != nil {
		return err
	}
	for _, p := range all {
		_, err := tx.ExecContext(ctx, `INSERT INTO agents(
			uid, username, name, role, harness, model, knowledge_root,
			languages, assigned, configuration, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(uid) DO UPDATE SET username=excluded.username, name=excluded.name, role=excluded.role, harness=excluded.harness, model=excluded.model, knowledge_root=excluded.knowledge_root, languages=excluded.languages, assigned=excluded.assigned, configuration=excluded.configuration, updated_at=excluded.updated_at, status='ACTIVE'`,
			p.ID, p.Username, p.Name, p.Role, p.Harness, p.Model, p.KnowledgeRoot,
			p.languages, p.assigned, p.config, utcNow())
		if err != nil {
			return fmt.Errorf("save agent %q: %w", p.ID, err)
		}
	}
	return tx.Commit()
}

func (s *DesktopStore) Agents(ctx context.Context) ([]json.RawMessage, error) {
	return s.records(ctx, "SELECT configuration FROM agents WHERE status = 'ACTIVE' ORDER BY id")
}

func (s *DesktopStore) Issues(ctx context.Context) ([]json.RawMessage, error) {
	return s.records(ctx, "SELECT record FROM issues ORDER BY id")
}

// SaveIssue creates an issue and its initial history atomically. Retrying the
// identical create succeeds; an ID collision with different intent is rejected.
func (s *DesktopStore) SaveIssue(ctx context.Context, id string, record json.RawMessage) (err error) {
	var issue issueRecord
	if err := json.Unmarshal(record, &issue); err != nil {
		return fmt.Errorf("decode issue: %w", err)
	}
	if !validUID(id) || issue.ID != id || strings.TrimSpace(issue.Title) == "" {
		return fmt.Errorf("invalid issue record %q", id)
	}
	if issue.Status == "" {
		issue.Status = "BACKLOG"
	}
	if !validIssueStatus(issue.Status) {
		return fmt.Errorf("invalid issue status %q", issue.Status)
	}
	if issue.Priority == "" {
		issue.Priority = "NO_PRIORITY"
	}
	if !validIssuePriority(issue.Priority) {
		return fmt.Errorf("invalid issue priority %q", issue.Priority)
	}
	if issue.CreatedAt == "" {
		issue.CreatedAt = utcNow()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { err = rollbackOnReturn(tx, err) }()
	assigneeID, err := resolveAgentID(ctx, tx, issue.Assignee)
	if err != nil {
		return err
	}
	reviewerID, err := resolveAgentID(ctx, tx, issue.Reviewer)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO issues(
		uid, issue_key, project_id, title, description, acceptance_criteria,
		assignee_id, reviewer_id, repository_id, priority, status,
		created_at, updated_at, record
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(uid) DO NOTHING`,
		id, issue.IssueKey, nullableReference(issue.Project), issue.Title, issue.Description, issue.Criteria,
		assigneeID, reviewerID, nullableReference(issue.Repository), issue.Priority, issue.Status,
		issue.CreatedAt, utcNow(), string(record))
	if err != nil {
		return err
	}
	inserted, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if inserted == 0 {
		var existing string
		if err := tx.QueryRowContext(ctx, "SELECT record FROM issues WHERE uid = ?", id).Scan(&existing); err != nil {
			return err
		}
		if existing != string(record) {
			return ErrDesktopConflict
		}
		return tx.Commit()
	}
	internalID, err := res.LastInsertId()
	if err != nil {
		return err
	}
	for i, comment := range issue.Comments {
		at := comment.At
		if at == "" {
			at = issue.CreatedAt
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO issue_comments(
			issue_id, seq, actor, body, created_at
		) VALUES (?, ?, 'Director', ?, ?)`,
			internalID, i+1, comment.Body, at); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO issue_activities(
		issue_id, seq, kind, actor, summary, created_at
	) VALUES (?, 1, 'CREATED', 'Director', 'Issue created', ?)`,
		internalID, utcNow()); err != nil {
		return err
	}
	return tx.Commit()
}

var issueTransitions = map[string][]string{
	"BACKLOG":     {"TODO"},
	"TODO":        {"BACKLOG", "IN_PROGRESS"},
	"IN_PROGRESS": {"TODO", "IN_REVIEW"},
	"IN_REVIEW":   {"IN_PROGRESS", "DONE"},
	"DONE":        {},
}

func validIssuePriority(priority string) bool {
	switch priority {
	case "URGENT", "HIGH", "MEDIUM", "LOW", "LOWEST", "NO_PRIORITY":
		return true
	default:
		return false
	}
}

func validIssueStatus(status string) bool {
	_, ok := issueTransitions[status]
	return ok
}

// TransitionIssueStatus uses an optimistic revision guard, validates the
// transition under the SQLite write lock, and persists history with the state.
func (s *DesktopStore) TransitionIssueStatus(ctx context.Context, id, next, actor string, expectedRevision int64) (_ int64, err error) {
	if actor == "" || expectedRevision < 1 || !validIssueStatus(next) {
		return 0, ErrInvalidTransition
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { err = rollbackOnReturn(tx, err) }()
	var previous string
	var revision, internalID int64
	if err := tx.QueryRowContext(ctx, "SELECT status, revision, id FROM issues WHERE uid = ?", id).Scan(&previous, &revision, &internalID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrDesktopNotFound
		}
		return 0, err
	}
	if revision != expectedRevision {
		return 0, ErrDesktopConflict
	}
	allowed := false
	for _, candidate := range issueTransitions[previous] {
		if candidate == next {
			allowed = true
			break
		}
	}
	if !allowed {
		return 0, ErrInvalidTransition
	}
	at := utcNow()
	res, err := tx.ExecContext(ctx, `UPDATE issues
		SET status = ?, revision = revision + 1, updated_at = ?,
			record = json_set(record, '$.status', ?)
		WHERE id = ? AND revision = ?`, next, at, next, internalID, expectedRevision)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if n != 1 {
		return 0, ErrDesktopConflict
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) + 1 FROM issue_activities WHERE issue_id = ?", internalID).Scan(&seq); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO issue_activities(
		issue_id, seq, kind, actor, summary, created_at
	) VALUES (?, ?, 'STATUS_CHANGED', ?, ?, ?)`,
		internalID, seq, actor, previous+" -> "+next, at); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return revision + 1, nil
}

// SaveAgentSnapshot is immutable and retry-idempotent. Reusing a run/agent ID
// with different configuration is a hard conflict, not an overwrite.
func (s *DesktopStore) SaveAgentSnapshot(ctx context.Context, runID, agentID string, profile json.RawMessage) (err error) {
	if runID == "" || agentID == "" || !json.Valid(profile) {
		return fmt.Errorf("invalid agent snapshot")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { err = rollbackOnReturn(tx, err) }()
	internalID, err := resolveAgentID(ctx, tx, agentID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_run_snapshots(
		run_id, agent_id, configuration, created_at
	) VALUES (?, ?, ?, ?) ON CONFLICT(run_id, agent_id) DO NOTHING`,
		runID, internalID, string(profile), utcNow()); err != nil {
		return err
	}
	var existing string
	if err := tx.QueryRowContext(ctx, `SELECT configuration FROM agent_run_snapshots
		WHERE run_id = ? AND agent_id = ?`, runID, internalID).Scan(&existing); err != nil {
		return err
	}
	if existing != string(profile) {
		return ErrDesktopConflict
	}
	return tx.Commit()
}

func (s *DesktopStore) records(ctx context.Context, query string) ([]json.RawMessage, error) {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	out := []json.RawMessage{}
	for rows.Next() {
		var record string
		if err := rows.Scan(&record); err != nil {
			return nil, finishRows(rows, "close desktop record rows", err)
		}
		out = append(out, json.RawMessage(record))
	}
	if err := rows.Err(); err != nil {
		return nil, finishRows(rows, "close desktop record rows", err)
	}
	if err := finishRows(rows, "close desktop record rows", nil); err != nil {
		return nil, err
	}
	return out, nil
}

func resolveAgentID(ctx context.Context, tx *sql.Tx, uid string) (sql.NullInt64, error) {
	if uid == "" || uid == "Unassigned" {
		return sql.NullInt64{}, nil
	}
	var id sql.NullInt64
	err := tx.QueryRowContext(ctx, "SELECT id FROM agents WHERE uid = ?", uid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return id, ErrDesktopNotFound
	}
	return id, err
}

func validUID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.String() == value && id.Variant() == uuid.RFC4122 && (id.Version() == 4 || id.Version() == 7)
}

func nullableReference(value string) any {
	if value == "" || value == "Unassigned" {
		return nil
	}
	return value
}
