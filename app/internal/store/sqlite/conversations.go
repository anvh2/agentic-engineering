package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

// visibleConversation lists an issue conversation's messages. Ownership and
// attempt come from the message record, written once when it was created; a
// message of unknown attempt reports attempt zero.
const visibleConversation = `WITH visible AS (
	SELECT m.seq AS seq, m.from_username AS from_username, m.to_username AS to_username, m.body AS body,
		m.created_at AS created_at, coalesce(ea.number, 0) AS attempt,
		CASE WHEN m.from_username = 'human' THEN m.idempotency_key ELSE '' END AS request_id,
		coalesce(p.agent_name, '') AS from_name, coalesce(p.agent, '') AS from_harness, coalesce(p.duty, '') AS from_duty,
		m.deliveries AS deliveries
	FROM conversations c
	JOIN messages m ON m.conversation_id = c.id
	LEFT JOIN execution_attempts ea ON ea.id = m.execution_attempt_id
	LEFT JOIN execution_participants p ON p.generation = m.generation AND p.username = m.from_username
	WHERE c.ref_source = 'ISSUE' AND c.ref_id = ?
)`

// storedDelivery is one element of a message's deliveries column.
type storedDelivery struct {
	Recipient string  `json:"recipient"`
	Status    string  `json:"status"`
	TurnID    *string `json:"turnId"`
	Error     string  `json:"error"`
}

// ConversationMessages returns one bounded page of an issue conversation,
// oldest first within the page, and whether older messages match.
func (s *Store) ConversationMessages(ctx context.Context, q collaborationapi.ConversationQuery) ([]collaborationapi.ConversationMessage, bool, error) {
	rows, err := s.db.QueryContext(ctx, visibleConversation+`
		SELECT seq, from_username, to_username, body, created_at, attempt, request_id, from_name, from_harness, from_duty, deliveries
		FROM visible WHERE (? = 0 OR attempt = ?) AND (? = 0 OR seq < ?) ORDER BY seq DESC LIMIT ?`,
		q.IssueUID, q.Attempt, q.Attempt, q.BeforeSeq, q.BeforeSeq, q.Limit+1)
	if err != nil {
		return nil, false, err
	}
	var newestFirst []collaborationapi.ConversationMessage
	for rows.Next() {
		var m collaborationapi.ConversationMessage
		var deliveries string
		if err := rows.Scan(&m.Seq, &m.From, &m.To, &m.Body, &m.At, &m.Attempt, &m.RequestID,
			&m.FromName, &m.FromHarness, &m.FromDuty, &deliveries); err != nil {
			return nil, false, finishRows(rows, "close conversation messages", err)
		}
		var stored []storedDelivery
		if err := json.Unmarshal([]byte(deliveries), &stored); err != nil {
			return nil, false, finishRows(rows, "decode message deliveries", err)
		}
		for _, d := range stored {
			delivery := collmodel.MessageDelivery{MessageSeq: m.Seq, Recipient: d.Recipient, Status: d.Status, Error: d.Error}
			if d.TurnID != nil {
				delivery.TurnID = *d.TurnID
			}
			m.Deliveries = append(m.Deliveries, delivery)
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
	return newestFirst, hasMore, nil
}

// SaveMessageDeliveries records, in one transaction, the delivery state of
// Director messages to their recipients. A recipient has one state per message;
// a later call replaces it. Only a delivery that carried a turn names one; a
// replay that queues the message again keeps the turn that last carried it out
// of view.
func (s *Store) SaveMessageDeliveries(ctx context.Context, deliveries []collmodel.MessageDelivery) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		for _, d := range deliveries {
			if !slices.Contains([]string{collmodel.MessageDeliveryQueued, collmodel.MessageDeliveryDelivered, collmodel.MessageDeliveryFailed}, d.Status) {
				return fmt.Errorf("unknown delivery status %q", d.Status)
			}
			db := bind(tx)
			var record collmodel.Message
			if err := collmodel.NewMessageQuerySet(ctx, db).SeqEq(d.MessageSeq).One(&record); err != nil {
				return missing(err)
			}
			document := record.Deliveries
			var stored []storedDelivery
			if err := json.Unmarshal([]byte(document), &stored); err != nil {
				return err
			}
			next := storedDelivery{Recipient: d.Recipient, Status: d.Status, TurnID: optional(d.TurnID), Error: d.Error}
			index := slices.IndexFunc(stored, func(s storedDelivery) bool { return s.Recipient == d.Recipient })
			if index < 0 {
				stored = append(stored, next)
			} else {
				stored[index] = next
			}
			updated, err := json.Marshal(stored)
			if err != nil {
				return err
			}
			if err := collmodel.NewMessageQuerySet(ctx, db).SeqEq(d.MessageSeq).GetUpdater().SetDeliveries(string(updated)).Update(); err != nil {
				return err
			}
		}
		return nil
	})
}

// ConversationAttempts counts the conversation's messages per attempt.
func (s *Store) ConversationAttempts(ctx context.Context, issueUID string) ([]collaborationapi.ConversationAttempt, error) {
	rows, err := s.db.QueryContext(ctx, visibleConversation+`
		SELECT attempt, count(*), max(seq) FROM visible GROUP BY attempt ORDER BY attempt`, issueUID)
	if err != nil {
		return nil, err
	}
	var result []collaborationapi.ConversationAttempt
	for rows.Next() {
		var a collaborationapi.ConversationAttempt
		if err := rows.Scan(&a.Attempt, &a.Messages, &a.LastSeq); err != nil {
			return nil, finishRows(rows, "close conversation attempts", err)
		}
		result = append(result, a)
	}
	return result, finishRows(rows, "close conversation attempts", rows.Err())
}
