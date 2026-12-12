package sqlite

import (
	"context"
	"fmt"
	"strings"
	"time"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// directorUsername is the sender of the Director's messages; the issue-wide
// idempotency index applies to it only.
const directorUsername = "human"

func (s *Coordination) RequireRecipient(ctx context.Context, objectiveID, username string) error {
	var one int
	return missing(s.queries.QueryRowContext(ctx, `SELECT 1 FROM execution_participants WHERE generation = ? AND username = ?`,
		objectiveID, username).Scan(&one))
}

func (s *Coordination) FindMessageReplay(ctx context.Context, objectiveID, from, key string) (collmodel.Message, string, error) {
	message := collmodel.Message{ObjectiveID: objectiveID, From: from}
	var digest string
	err := s.queries.QueryRowContext(ctx, `SELECT seq, id, to_username, body, created_at, body_sha256 FROM messages
        WHERE generation = ? AND from_username = ? AND idempotency_key = ? AND kind <> 'CHAT'`, objectiveID, from, key).
		Scan(&message.Seq, &message.ID, &message.To, &message.Body, scanTime(&message.CreatedAt), &digest)
	return message, digest, missing(err)
}

// FindIssueMessageReplay implements store.Messages.
func (s *Coordination) FindIssueMessageReplay(ctx context.Context, issueUID, key string) (collmodel.Message, error) {
	message := collmodel.Message{From: directorUsername}
	err := s.queries.QueryRowContext(ctx, `SELECT m.seq, m.id, m.generation, m.to_username, m.body, m.created_at
		FROM messages m JOIN conversations c ON c.id = m.conversation_id JOIN issues i ON i.id = c.issue_id
		WHERE i.uid = ? AND m.from_username = ? AND m.idempotency_key = ? AND m.kind <> 'CHAT'`, issueUID, directorUsername, key).
		Scan(&message.Seq, &message.ID, &message.ObjectiveID, &message.To, &message.Body, scanTime(&message.CreatedAt))
	return message, missing(err)
}

// InsertMessage records the conversation, kind and attempt a message belongs
// to in the same statement that creates it, so the attribution is never
// revised. The conversation is the one of the issue that owns the generation.
// A Director message takes the attempt it names. An agent message takes the
// attempt of the turn that wrote it.
func (s *Coordination) InsertMessage(ctx context.Context, input collmodel.MessageInsert) (int64, error) {
	m := input.Message
	var issueUID string
	var attempt int
	if input.Binding != nil {
		issueUID, attempt = input.Binding.IssueUID, input.Binding.Attempt
	}
	kind, verdict, summary, verification := "MAIL", any(nil), "", ""
	if input.Review != nil {
		kind, verdict, summary, verification = "REVIEW", string(input.Review.Verdict), input.Review.Summary, input.Review.Verification
	} else if strings.HasPrefix(input.Key, collmodel.HandoffKeyPrefix) {
		kind = "HANDOFF"
	}
	res, err := s.queries.ExecContext(ctx, `INSERT INTO messages(id, conversation_id, kind, generation, execution_attempt_id, from_username,
		from_turn_id, to_username, body, body_sha256, idempotency_key, verdict, summary, verification, created_at)
		SELECT ?1, c.id, ?2, ?3,
			coalesce((SELECT ea.id FROM execution_attempts ea WHERE ea.execution_id = e.id AND ea.number = nullif(?4, 0)),
				(SELECT t.attempt_id FROM execution_turns t WHERE t.id = ?5)),
			?6, ?5, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14
		FROM executions e JOIN issues i ON i.id = e.issue_id JOIN conversations c ON c.issue_id = e.issue_id
		WHERE e.id = (SELECT execution_id FROM execution_participants WHERE generation = ?3 LIMIT 1)
		  AND (?15 = '' OR i.uid = ?15)`,
		m.ID, kind, m.ObjectiveID, attempt, input.TurnID, m.From, m.To, m.Body, input.Digest, input.Key,
		verdict, summary, verification, m.CreatedAt.Format(time.RFC3339Nano), issueUID)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = fmt.Errorf("%w: no execution conversation holds the generation %q", store.ErrMissing, m.ObjectiveID)
		}
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Coordination) ReadCursor(ctx context.Context, participantID string) (int64, error) {
	var seq int64
	err := s.queries.QueryRowContext(ctx, `SELECT read_seq FROM execution_participants WHERE id = ?`, participantID).Scan(&seq)
	return seq, missing(err)
}

func (s *Coordination) AdvanceReadCursor(ctx context.Context, participantID string, seq int64) error {
	_, err := s.queries.ExecContext(ctx, `UPDATE execution_participants SET read_seq = MAX(read_seq, ?) WHERE id = ?`, seq, participantID)
	return err
}

func (s *Coordination) ListInbox(ctx context.Context, principal coordination.Principal, after int64, limit int) ([]collmodel.Message, error) {
	return s.listMessages(ctx, principal.ObjectiveID, `SELECT seq, id, from_username, to_username, body, created_at FROM messages
        WHERE generation = ? AND kind <> 'CHAT' AND seq > ? AND from_username <> ? AND (to_username = '' OR to_username = ?)
        ORDER BY seq LIMIT ?`, principal.ObjectiveID, after, principal.Username, principal.Username, limit)
}

func (s *Coordination) ListMessages(ctx context.Context, objectiveID string, after int64, limit int) ([]collmodel.Message, error) {
	return s.listMessages(ctx, objectiveID, `SELECT seq, id, from_username, to_username, body, created_at FROM messages
        WHERE generation = ? AND kind <> 'CHAT' AND seq > ? ORDER BY seq LIMIT ?`, objectiveID, after, limit)
}

func (s *Coordination) listMessages(ctx context.Context, objectiveID, query string, args ...any) (_ []collmodel.Message, err error) {
	rows, err := s.queries.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = finishRows(rows, "close message rows", err) }()
	var messages []collmodel.Message
	for rows.Next() {
		m := collmodel.Message{ObjectiveID: objectiveID}
		if err := rows.Scan(&m.Seq, &m.ID, &m.From, &m.To, &m.Body, scanTime(&m.CreatedAt)); err != nil {
			return nil, err
		}
		messages = append(messages, m)
	}
	return messages, rows.Err()
}
