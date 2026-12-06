package sqlite

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// visibleConversation lists an issue conversation's messages. Ownership and
// attempt come from the message record, written once when it was created; a
// message of unknown attempt reports attempt zero.
const visibleConversation = `WITH visible AS (
	SELECT m.seq AS seq, m.from_username AS from_username, m.to_username AS to_username, m.body AS body,
		m.created_at AS created_at, coalesce(ea.number, 0) AS attempt,
		CASE WHEN m.from_username = 'human' THEN m.idempotency_key ELSE '' END AS request_id,
		coalesce(p.agent_name, '') AS from_name, coalesce(p.agent, '') AS from_harness, coalesce(p.duty, '') AS from_duty
	FROM issue_conversations c
	JOIN messages m ON m.issue_id = c.issue_id
	LEFT JOIN execution_attempts ea ON ea.id = m.execution_attempt_id
	LEFT JOIN participants p ON p.objective_id = m.objective_id AND p.username = m.from_username
	WHERE c.uid = ?
)`

// ConversationMessages implements store.Executions.
func (s *Coordination) ConversationMessages(ctx context.Context, q store.ConversationQuery) (store.ConversationPage, error) {
	rows, err := s.db.QueryContext(ctx, visibleConversation+`
		SELECT seq, from_username, to_username, body, created_at, attempt, request_id, from_name, from_harness, from_duty
		FROM visible WHERE (? = 0 OR attempt = ?) AND (? = 0 OR seq < ?) ORDER BY seq DESC LIMIT ?`,
		q.IssueUID, q.Attempt, q.Attempt, q.BeforeSeq, q.BeforeSeq, q.Limit+1)
	if err != nil {
		return store.ConversationPage{}, err
	}
	var newestFirst []store.ConversationMessage
	for rows.Next() {
		var m store.ConversationMessage
		if err := rows.Scan(&m.Seq, &m.From, &m.To, &m.Body, scanTime(&m.At), &m.Attempt, &m.RequestID,
			&m.FromName, &m.FromHarness, &m.FromDuty); err != nil {
			return store.ConversationPage{}, finishRows(rows, "close conversation messages", err)
		}
		newestFirst = append(newestFirst, m)
	}
	if err := finishRows(rows, "close conversation messages", rows.Err()); err != nil {
		return store.ConversationPage{}, err
	}
	page := store.ConversationPage{HasMore: len(newestFirst) > q.Limit}
	if page.HasMore {
		newestFirst = newestFirst[:q.Limit]
	}
	page.Messages = make([]store.ConversationMessage, len(newestFirst))
	for i, m := range newestFirst {
		page.Messages[len(newestFirst)-1-i] = m
	}
	return page, nil
}

// ConversationAttempts implements store.Executions.
func (s *Coordination) ConversationAttempts(ctx context.Context, issueUID string) ([]store.ConversationAttempt, error) {
	rows, err := s.db.QueryContext(ctx, visibleConversation+`
		SELECT attempt, count(*), max(seq) FROM visible GROUP BY attempt ORDER BY attempt`, issueUID)
	if err != nil {
		return nil, err
	}
	var result []store.ConversationAttempt
	for rows.Next() {
		var a store.ConversationAttempt
		if err := rows.Scan(&a.Attempt, &a.Messages, &a.LastSeq); err != nil {
			return nil, finishRows(rows, "close conversation attempts", err)
		}
		result = append(result, a)
	}
	return result, finishRows(rows, "close conversation attempts", rows.Err())
}
