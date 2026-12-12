package sqlite

import (
	"context"
	"database/sql"
	"slices"

	"gorm.io/gorm/clause"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

// visibleConversation lists an issue conversation's messages. Ownership and
// attempt come from the message record, written once when it was created; a
// message of unknown attempt reports attempt zero.
const visibleConversation = `WITH visible AS (
	SELECT m.seq AS seq, m.from_username AS from_username, m.to_username AS to_username, m.body AS body,
		m.created_at AS created_at, coalesce(ea.number, 0) AS attempt,
		CASE WHEN m.from_username = 'human' THEN m.idempotency_key ELSE '' END AS request_id,
		coalesce(p.agent_name, '') AS from_name, coalesce(p.agent, '') AS from_harness, coalesce(p.duty, '') AS from_duty
	FROM issues i
	JOIN conversations c ON c.issue_id = i.id
	JOIN messages m ON m.conversation_id = c.id
	LEFT JOIN execution_attempts ea ON ea.id = m.execution_attempt_id
	LEFT JOIN execution_participants p ON p.generation = m.generation AND p.username = m.from_username
	WHERE i.uid = ?
)`

// ConversationMessages returns one bounded page of an issue conversation,
// oldest first within the page, and whether older messages match.
func (s *Store) ConversationMessages(ctx context.Context, q collmodel.ConversationQuery) ([]collmodel.ConversationMessage, bool, error) {
	rows, err := s.db.QueryContext(ctx, visibleConversation+`
		SELECT seq, from_username, to_username, body, created_at, attempt, request_id, from_name, from_harness, from_duty
		FROM visible WHERE (? = 0 OR attempt = ?) AND (? = 0 OR seq < ?) ORDER BY seq DESC LIMIT ?`,
		q.IssueUID, q.Attempt, q.Attempt, q.BeforeSeq, q.BeforeSeq, q.Limit+1)
	if err != nil {
		return nil, false, err
	}
	var newestFirst []collmodel.ConversationMessage
	for rows.Next() {
		var m collmodel.ConversationMessage
		if err := rows.Scan(&m.Seq, &m.From, &m.To, &m.Body, &m.At, &m.Attempt, &m.RequestID,
			&m.FromName, &m.FromHarness, &m.FromDuty); err != nil {
			return nil, false, finishRows(rows, "close conversation messages", err)
		}
		newestFirst = append(newestFirst, m)
	}
	if err := finishRows(rows, "close conversation messages", rows.Err()); err != nil {
		return nil, false, err
	}
	hasMore := len(newestFirst) > q.Limit
	if hasMore {
		newestFirst = newestFirst[:q.Limit]
	}
	slices.Reverse(newestFirst)
	if err := s.attachDeliveries(ctx, newestFirst); err != nil {
		return nil, false, err
	}
	return newestFirst, hasMore, nil
}

// attachDeliveries reads the delivery states of the page's messages in one
// query, so a page costs two reads however many messages it holds.
func (s *Store) attachDeliveries(ctx context.Context, messages []collmodel.ConversationMessage) error {
	if len(messages) == 0 {
		return nil
	}
	index := make(map[int64]int, len(messages))
	seqs := make([]int64, len(messages))
	for i, m := range messages {
		index[m.Seq], seqs[i] = i, m.Seq
	}
	var rows []collmodel.MessageDeliveryRow
	err := collmodel.NewMessageDeliveryRowQuerySet(ctx, s.orm).MessageSeqIn(seqs...).
		OrderAscByMessageSeq().OrderAscByID().All(&rows)
	if err != nil {
		return err
	}
	for _, row := range rows {
		delivery := collmodel.MessageDelivery{
			MessageSeq: row.MessageSeq,
			Recipient:  row.RecipientUsername,
			Status:     row.Status,
			Error:      row.Error,
		}
		if row.TurnID != nil {
			delivery.TurnID = *row.TurnID
		}
		m := &messages[index[row.MessageSeq]]
		m.Deliveries = append(m.Deliveries, delivery)
	}
	return nil
}

// replaceDelivery keeps one state per message and recipient, and the time the
// message was first queued.
var replaceDelivery = clause.OnConflict{
	Columns:   []clause.Column{{Name: "message_seq"}, {Name: "recipient_username"}},
	DoUpdates: clause.AssignmentColumns([]string{"status", "turn_id", "error", "updated_at"}),
}

// SaveMessageDeliveries records, in one transaction, the delivery state of
// Director messages to their recipients. A recipient has one state per message;
// a later call replaces it.
func (s *Store) SaveMessageDeliveries(ctx context.Context, deliveries []collmodel.MessageDelivery) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		for _, d := range deliveries {
			at := utcNow()
			// Only a delivery that carried a turn names one; a replay that queues
			// the message again keeps the turn that last carried it out of view.
			row := collmodel.MessageDeliveryRow{
				MessageSeq:        d.MessageSeq,
				RecipientUsername: d.Recipient,
				Status:            d.Status,
				TurnID:            optional(d.TurnID),
				Error:             d.Error,
				CreatedAt:         at,
				UpdatedAt:         at,
			}
			if err := row.Create(db.WithContext(ctx).Clauses(replaceDelivery)); err != nil {
				return err
			}
		}
		return nil
	})
}

// ConversationAttempts counts the conversation's messages per attempt.
func (s *Store) ConversationAttempts(ctx context.Context, issueUID string) ([]collmodel.ConversationAttempt, error) {
	rows, err := s.db.QueryContext(ctx, visibleConversation+`
		SELECT attempt, count(*), max(seq) FROM visible GROUP BY attempt ORDER BY attempt`, issueUID)
	if err != nil {
		return nil, err
	}
	var result []collmodel.ConversationAttempt
	for rows.Next() {
		var a collmodel.ConversationAttempt
		if err := rows.Scan(&a.Attempt, &a.Messages, &a.LastSeq); err != nil {
			return nil, finishRows(rows, "close conversation attempts", err)
		}
		result = append(result, a)
	}
	return result, finishRows(rows, "close conversation attempts", rows.Err())
}
