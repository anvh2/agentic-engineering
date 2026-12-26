package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const maxChatMessages = 500

func (s *Store) SaveMessage(ctx context.Context, message models.Message) (models.Message, bool, error) {
	var created bool
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		if message.Key != nil {
			var stored models.Message
			err := models.NewMessageQuerySet(ctx, db).ConversationIDEq(message.ConversationID).SenderEq(message.Sender).KeyEq(*message.Key).One(&stored)
			if err == nil {
				if stored.Checksum == nil || message.Checksum == nil || *stored.Checksum != *message.Checksum {
					return store.ErrStale
				}
				message = stored
				return nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		now := time.Now().UTC()
		message.ID, message.CreatedAt, message.UpdatedAt = 0, now, now
		created = true
		return message.Create(db.WithContext(ctx))
	})
	return message, created && err == nil, err
}

func (s *Store) Messages(ctx context.Context, executionID, afterID int64, limit int) ([]models.Message, error) {
	var messages []models.Message
	err := models.NewMessageQuerySet(ctx, s.orm).ExecutionIDEq(executionID).IDGt(afterID).OrderAscByID().Limit(limit).All(&messages)
	return messages, err
}

func (s *Store) Inbox(ctx context.Context, executionID int64, username string, afterID int64, limit int) ([]models.Message, error) {
	var messages []models.Message
	err := models.NewMessageQuerySet(ctx, s.orm).ExecutionIDEq(executionID).IDGt(afterID).SenderNe(username).
		RecipientIn("", username).OrderAscByID().Limit(limit).All(&messages)
	return messages, err
}

func (s *Store) HasHandoff(ctx context.Context, executionID int64) (bool, error) {
	count, err := models.NewMessageQuerySet(ctx, s.orm).ExecutionIDEq(executionID).TypeEq(models.MessageTypeHandoff).Count()
	return count > 0, err
}

func (s *Store) Reviews(ctx context.Context, executionID int64) ([]models.Message, error) {
	var reviews []models.Message
	err := models.NewMessageQuerySet(ctx, s.orm).ExecutionIDEq(executionID).TypeEq(models.MessageTypeReview).OrderAscByID().All(&reviews)
	return reviews, err
}

func (s *Store) Review(ctx context.Context, key string) (models.Message, error) {
	var review models.Message
	err := models.NewMessageQuerySet(ctx, s.orm).TypeEq(models.MessageTypeReview).KeyEq(key).One(&review)
	return review, missing(err)
}

func (s *Store) LatestVerdict(ctx context.Context, executionID int64) (models.ReviewVerdict, error) {
	var review models.Message
	err := models.NewMessageQuerySet(ctx, s.orm).ExecutionIDEq(executionID).TypeEq(models.MessageTypeReview).OrderDescByID().One(&review)
	return review.Verdict, missing(err)
}

func (s *Store) ChatMessages(ctx context.Context, conversationID int64, limit int) ([]models.Message, error) {
	if limit <= 0 || limit > maxChatMessages {
		limit = maxChatMessages
	}
	var newestFirst []models.Message
	err := models.NewMessageQuerySet(ctx, s.orm).ConversationIDEq(conversationID).OrderDescByID().Limit(limit).All(&newestFirst)
	for i, j := 0, len(newestFirst)-1; i < j; i, j = i+1, j-1 {
		newestFirst[i], newestFirst[j] = newestFirst[j], newestFirst[i]
	}
	return newestFirst, err
}

func (s *Store) AppendChatMessages(ctx context.Context, conversationID int64, entries []api.ChatEntry) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		now := time.Now().UTC()
		for _, entry := range entries {
			message := entry.Message
			message.ID, message.ConversationID, message.CreatedAt, message.UpdatedAt = 0, conversationID, now, now
			if err := message.Create(db.WithContext(ctx)); err != nil {
				return err
			}
			if entry.Usage == nil {
				continue
			}
			usage := *entry.Usage
			usage.ID, usage.TurnID, usage.MessageID, usage.CreatedAt = 0, nil, &message.ID, now
			if err := usage.Create(db.WithContext(ctx)); err != nil {
				return err
			}
		}
		return models.NewConversationQuerySet(ctx, db).IDEq(conversationID).GetUpdater().SetUpdatedAt(now).Update()
	})
}

func (s *Store) ChatUsage(ctx context.Context) ([]api.ChatUsageRow, int64, error) {
	var rows []api.ChatUsageRow
	err := s.orm.WithContext(ctx).Raw(`SELECT harness, count(*) AS replies,
		count(uncached_input) AS token_replies, coalesce(sum(uncached_input), 0) AS input, coalesce(sum(cache_read), 0) AS cache_read,
		coalesce(sum(cache_write), 0) AS cache_write, coalesce(sum(output), 0) AS output,
		count(cost_micro_usd) AS cost_replies, coalesce(sum(cost_micro_usd), 0) AS cost_micro_usd
		FROM usage WHERE message_id IS NOT NULL GROUP BY harness ORDER BY harness`).Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	var unrecorded int64
	err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM messages m JOIN conversations c ON c.id = m.conversation_id
		WHERE c.type IN ('AGENT', 'HARNESS') AND m.sender_type = 'AGENT'
		AND NOT EXISTS (SELECT 1 FROM usage u WHERE u.message_id = m.id)`).Scan(&unrecorded)
	return rows, unrecorded, err
}

// ConversationUsage returns the usage recorded for the replies of one
// conversation.
func (s *Store) ConversationUsage(ctx context.Context, conversationID int64) ([]models.Usage, error) {
	var rows []models.Usage
	err := s.orm.WithContext(ctx).Raw(`SELECT u.* FROM usage u JOIN messages m ON m.id = u.message_id
		WHERE m.conversation_id = ? ORDER BY u.message_id`, conversationID).Scan(&rows).Error
	return rows, err
}

// ChatTraceRows lists the direct conversations that have at least one reply,
// in one project (nil for every project), most recently active first. Agent
// and harness are those of the latest reply, as the trace detail reports them.
func (s *Store) ChatTraceRows(ctx context.Context, projectID *int64, limit int) ([]api.ChatTraceRow, error) {
	query := `SELECT c.id AS conversation_id, c.project_id, CAST(c.ref_id AS INTEGER) AS agent_id, c.metadata,
		f.created_at AS started_at, l.created_at AS ended_at,
		(SELECT count(*) FROM messages m WHERE m.conversation_id = c.id AND m.sender_type = 'HUMAN') AS prompts,
		(SELECT count(*) FROM messages m WHERE m.conversation_id = c.id AND m.sender_type = 'AGENT') AS replies,
		count(u.id) AS recorded, sum(u.uncached_input) AS input, sum(u.cache_read) AS cache_read,
		sum(u.cache_write) AS cache_write, sum(u.output) AS output, sum(u.reasoning) AS reasoning,
		count(u.cost_micro_usd) AS cost_replies, sum(u.cost_micro_usd) AS cost_micro_usd,
		(SELECT m.sender FROM messages m WHERE m.conversation_id = c.id AND m.sender_type = 'AGENT'
			ORDER BY m.id DESC LIMIT 1) AS agent,
		coalesce((SELECT json_extract(m.metadata, '$.run.harness') FROM messages m
			WHERE m.conversation_id = c.id AND m.sender_type = 'AGENT' AND json_valid(m.metadata)
			AND json_extract(m.metadata, '$.run.harness') IS NOT NULL ORDER BY m.id DESC LIMIT 1), '') AS harness
		FROM conversations c
		JOIN messages f ON f.id = (SELECT min(m.id) FROM messages m WHERE m.conversation_id = c.id)
		JOIN messages l ON l.id = (SELECT max(m.id) FROM messages m WHERE m.conversation_id = c.id)
		LEFT JOIN messages r ON r.conversation_id = c.id AND r.sender_type = 'AGENT'
		LEFT JOIN usage u ON u.message_id = r.id
		WHERE c.type = 'AGENT' AND EXISTS (SELECT 1 FROM messages m WHERE m.conversation_id = c.id AND m.sender_type = 'AGENT')`
	var arguments []any
	if projectID != nil {
		query += ` AND c.project_id = ?`
		arguments = append(arguments, *projectID)
	}
	query += ` GROUP BY c.id ORDER BY l.id DESC LIMIT ?`
	arguments = append(arguments, limit)
	var rows []api.ChatTraceRow
	err := s.orm.WithContext(ctx).Raw(query, arguments...).Scan(&rows).Error
	return rows, err
}
