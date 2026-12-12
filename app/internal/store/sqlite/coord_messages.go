package sqlite

import (
	"context"
	"time"

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

// directorUsername is the sender of the Director's messages; the issue-wide
// idempotency index applies to it only.
const directorUsername = "human"

func (s *Coordination) RequireRecipient(ctx context.Context, objectiveID, username string) error {
	var one int
	return missing(s.queries.QueryRowContext(ctx, `SELECT 1 FROM participants WHERE objective_id = ? AND username = ?`,
		objectiveID, username).Scan(&one))
}

func (s *Coordination) FindMessageReplay(ctx context.Context, objectiveID, from, key string) (coordination.Message, string, error) {
	message := coordination.Message{ObjectiveID: objectiveID, From: from}
	var digest string
	err := s.queries.QueryRowContext(ctx, `SELECT seq, id, to_username, body, created_at, body_sha256 FROM messages
        WHERE objective_id = ? AND from_username = ? AND idempotency_key = ?`, objectiveID, from, key).
		Scan(&message.Seq, &message.ID, &message.To, &message.Body, scanTime(&message.CreatedAt), &digest)
	return message, digest, missing(err)
}

// FindIssueMessageReplay implements store.Messages.
func (s *Coordination) FindIssueMessageReplay(ctx context.Context, issueUID, key string) (coordination.Message, error) {
	message := coordination.Message{From: directorUsername}
	err := s.queries.QueryRowContext(ctx, `SELECT m.seq, m.id, m.objective_id, m.to_username, m.body, m.created_at
		FROM messages m JOIN issue_conversations c ON c.issue_id = m.issue_id
		WHERE c.uid = ? AND m.from_username = ? AND m.idempotency_key = ?`, issueUID, directorUsername, key).
		Scan(&message.Seq, &message.ID, &message.ObjectiveID, &message.To, &message.Body, scanTime(&message.CreatedAt))
	return message, missing(err)
}

// InsertMessage records the conversation and attempt a message belongs to in
// the same statement that creates it, so the attribution is never revised. A
// Director message takes the attempt it names. An agent message takes the
// attempt of the run that wrote it; outside issue executions both stay NULL.
func (s *Coordination) InsertMessage(ctx context.Context, input coordination.MessageInsert) (int64, error) {
	m := input.Message
	var issueUID string
	var attempt int
	if input.Binding != nil {
		issueUID, attempt = input.Binding.IssueUID, input.Binding.Attempt
	}
	res, err := s.queries.ExecContext(ctx, `INSERT INTO messages(id, objective_id, from_username, from_turn_id, to_username, body, body_sha256,
		idempotency_key, created_at, issue_id, execution_attempt_id)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?,
			coalesce((SELECT c.issue_id FROM issue_conversations c WHERE c.uid = ?),
				(SELECT e.issue_id FROM execution_runs r JOIN execution_attempts ea ON ea.id = r.attempt_id
					JOIN executions e ON e.id = ea.execution_id WHERE r.turn_id = ?)),
			coalesce((SELECT ea.id FROM execution_attempts ea JOIN executions e ON e.id = ea.execution_id
					JOIN issue_conversations c ON c.issue_id = e.issue_id WHERE c.uid = ? AND ea.number = ?),
				(SELECT r.attempt_id FROM execution_runs r WHERE r.turn_id = ?))`,
		m.ID, m.ObjectiveID, m.From, input.TurnID, m.To, m.Body, input.Digest, input.Key, m.CreatedAt.Format(time.RFC3339Nano),
		issueUID, input.TurnID, issueUID, attempt, input.TurnID)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Coordination) ReadCursor(ctx context.Context, participantID string) (int64, error) {
	var seq int64
	err := s.queries.QueryRowContext(ctx, `SELECT read_seq FROM participants WHERE id = ?`, participantID).Scan(&seq)
	return seq, missing(err)
}

func (s *Coordination) AdvanceReadCursor(ctx context.Context, participantID string, seq int64) error {
	_, err := s.queries.ExecContext(ctx, `UPDATE participants SET read_seq = MAX(read_seq, ?) WHERE id = ?`, seq, participantID)
	return err
}

func (s *Coordination) ListInbox(ctx context.Context, principal coordination.Principal, after int64, limit int) ([]coordination.Message, error) {
	return s.listMessages(ctx, principal.ObjectiveID, `SELECT seq, id, from_username, to_username, body, created_at FROM messages
        WHERE objective_id = ? AND seq > ? AND from_username <> ? AND (to_username = '' OR to_username = ?)
        ORDER BY seq LIMIT ?`, principal.ObjectiveID, after, principal.Username, principal.Username, limit)
}

func (s *Coordination) ListMessages(ctx context.Context, objectiveID string, after int64, limit int) ([]coordination.Message, error) {
	return s.listMessages(ctx, objectiveID, `SELECT seq, id, from_username, to_username, body, created_at FROM messages
        WHERE objective_id = ? AND seq > ? ORDER BY seq LIMIT ?`, objectiveID, after, limit)
}

func (s *Coordination) listMessages(ctx context.Context, objectiveID, query string, args ...any) (_ []coordination.Message, err error) {
	rows, err := s.queries.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = finishRows(rows, "close message rows", err) }()
	var messages []coordination.Message
	for rows.Next() {
		m := coordination.Message{ObjectiveID: objectiveID}
		if err := rows.Scan(&m.Seq, &m.ID, &m.From, &m.To, &m.Body, scanTime(&m.CreatedAt)); err != nil {
			return nil, err
		}
		messages = append(messages, m)
	}
	return messages, rows.Err()
}
