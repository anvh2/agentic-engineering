package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"

	chat "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// maxChatMessages bounds one history read to the latest entries.
const maxChatMessages = 500

// chatAgent resolves the internal agent key; a console key has none.
func chatAgent(ctx context.Context, db *gorm.DB, key chat.Key) (*int64, error) {
	if key.AgentID == "" {
		return nil, nil
	}
	id, err := agentKey(ctx, db, key.AgentID)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// chatConversationID finds the conversation of a key. The condition matches
// the unique index over the scope, which treats an absent part as empty.
func chatConversationID(ctx context.Context, db *gorm.DB, key chat.Key) (int64, error) {
	agentID, err := chatAgent(ctx, db, key)
	if err != nil {
		return 0, err
	}
	var agent int64
	if agentID != nil {
		agent = *agentID
	}
	var row collmodel.ConversationRow
	err = db.WithContext(ctx).Select("id").
		Where("kind <> ? AND ifnull(agent_id, 0) = ? AND ifnull(harness, '') = ? AND ifnull(project_id, '') = ?",
			collmodel.ConversationIssue, agent, key.Harness, key.ProjectID).
		Take(&row).Error
	return row.ID, missing(err)
}

// ensureChatConversation returns the conversation's id, creating it first.
func ensureChatConversation(ctx context.Context, db *gorm.DB, key chat.Key) (int64, error) {
	id, err := chatConversationID(ctx, db, key)
	if !errors.Is(err, store.ErrMissing) {
		return id, err
	}
	agentID, err := chatAgent(ctx, db, key)
	if err != nil {
		return 0, err
	}
	kind := collmodel.ConversationAgent
	if agentID == nil {
		kind = collmodel.ConversationHarness
	}
	now := utcNow()
	row := collmodel.ConversationRow{
		Kind:      kind,
		AgentID:   agentID,
		Harness:   optional(key.Harness),
		ProjectID: optional(key.ProjectID),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := row.Create(db.WithContext(ctx).Omit("repository_dir", "last_session")); err != nil {
		return 0, fmt.Errorf("create chat conversation: %w", err)
	}
	return row.ID, nil
}

// ChatConversation returns the stored conversation, empty when nothing was said.
func (s *Store) ChatConversation(ctx context.Context, key chat.Key) (chat.Conversation, error) {
	return s.chatConversation(ctx, key, `SELECT role, author, body, blocks, error, created_at FROM (
		SELECT seq, role, author, body, blocks, error, created_at FROM messages
		WHERE conversation_id = ? AND kind = 'CHAT' ORDER BY seq DESC LIMIT ?) ORDER BY seq`, maxChatMessages)
}

// ChatRecollection returns the stored conversation as an agent is reminded of
// it: each text without the space around it and cut to bodyLimit characters,
// and no tool output. A conversation can hold megabytes of output, and a
// reminder uses none of it.
func (s *Store) ChatRecollection(ctx context.Context, key chat.Key, bodyLimit int) (chat.Conversation, error) {
	return s.chatConversation(ctx, key, `SELECT role, author, body, '[]', error, created_at FROM (
		SELECT seq, role, author, substr(trim(body, ' ' || char(9, 10, 13)), 1, ?3) AS body, error, created_at FROM messages
		WHERE conversation_id = ?1 AND kind = 'CHAT' ORDER BY seq DESC LIMIT ?2) ORDER BY seq`, maxChatMessages, bodyLimit)
}

// chatConversation reads a conversation with the given query of its messages,
// whose first argument is the conversation's id.
func (s *Store) chatConversation(ctx context.Context, key chat.Key, query string, args ...any) (chat.Conversation, error) {
	conversation := chat.Conversation{
		Key:         key,
		LastSession: json.RawMessage("{}"),
		Messages:    []chat.Message{},
	}
	id, err := chatConversationID(ctx, s.orm, key)
	if errors.Is(err, store.ErrMissing) {
		return conversation, nil
	}
	if err != nil {
		return conversation, err
	}
	var row collmodel.ConversationRow
	if err := collmodel.NewConversationRowQuerySet(ctx, s.orm).IDEq(id).One(&row); err != nil {
		return conversation, err
	}
	conversation.RepositoryDir = row.RepositoryDir
	conversation.LastSession = json.RawMessage(row.LastSession)
	rows, err := s.db.QueryContext(ctx, query, append([]any{id}, args...)...)
	if err != nil {
		return conversation, err
	}
	for rows.Next() {
		var (
			message chat.Message
			blocks  string
		)
		if err := rows.Scan(&message.Role, &message.Author, &message.Body, &blocks, &message.Error, &message.At); err != nil {
			return conversation, finishRows(rows, "read chat messages", err)
		}
		if err := json.Unmarshal([]byte(blocks), &message.Blocks); err != nil {
			return conversation, finishRows(rows, "decode chat blocks", err)
		}
		conversation.Messages = append(conversation.Messages, message)
	}
	return conversation, finishRows(rows, "close chat messages", rows.Err())
}

// AppendChatMessages stores entries in order, in one transaction.
func (s *Store) AppendChatMessages(ctx context.Context, key chat.Key, messages ...chat.Message) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		id, err := ensureChatConversation(ctx, db, key)
		if err != nil {
			return err
		}
		for _, message := range messages {
			blocks, err := json.Marshal(append([]chat.Block{}, message.Blocks...))
			if err != nil {
				return err
			}
			var random [10]byte
			if _, err := rand.Read(random[:]); err != nil {
				return fmt.Errorf("name chat message: %w", err)
			}
			role := string(message.Role)
			row := collmodel.MessageRow{
				ID:             "chat_" + hex.EncodeToString(random[:]),
				ConversationID: id,
				Kind:           collmodel.MessageChat,
				Role:           &role,
				Author:         message.Author,
				Body:           message.Body,
				Blocks:         string(blocks),
				Error:          message.Error,
				CreatedAt:      utcNow(),
			}
			if err := row.Create(db.WithContext(ctx)); err != nil {
				return err
			}
			if message.Usage == nil {
				continue
			}
			if err := saveChatUsage(ctx, tx, id, row.Seq, *message.Usage); err != nil {
				return err
			}
		}
		return collmodel.NewConversationRowQuerySet(ctx, db).IDEq(id).GetUpdater().SetUpdatedAt(utcNow()).Update()
	})
}

// SaveChatSession records what the harness last reported about its session.
func (s *Store) SaveChatSession(ctx context.Context, key chat.Key, session json.RawMessage) error {
	return s.updateChatConversation(ctx, key, func(u collmodel.ConversationRowUpdater) collmodel.ConversationRowUpdater {
		return u.SetLastSession(string(session))
	})
}

// SaveChatRepository records the chosen working directory.
func (s *Store) SaveChatRepository(ctx context.Context, key chat.Key, directory string) error {
	return s.updateChatConversation(ctx, key, func(u collmodel.ConversationRowUpdater) collmodel.ConversationRowUpdater {
		return u.SetRepositoryDir(directory)
	})
}

func (s *Store) updateChatConversation(ctx context.Context, key chat.Key,
	set func(collmodel.ConversationRowUpdater) collmodel.ConversationRowUpdater) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		id, err := ensureChatConversation(ctx, db, key)
		if err != nil {
			return err
		}
		updater := collmodel.NewConversationRowQuerySet(ctx, db).IDEq(id).GetUpdater()
		return set(updater).SetUpdatedAt(utcNow()).Update()
	})
}

// saveChatUsage stores what the harness reported for one reply, in the
// reply's own transaction. The harness reports its session cost cumulatively,
// so a reply's share is the difference to the previous reply of the same live
// session. When no earlier figure exists, or the counter went down, the share
// is unknown and stays NULL: it is never guessed and never zero.
func saveChatUsage(ctx context.Context, tx *sql.Tx, conversationID, messageID int64, usage chat.Usage) error {
	var share *float64
	if usage.SessionCost != nil {
		if !usage.SessionReused {
			share = usage.SessionCost
		} else {
			var previous sql.NullFloat64
			err := tx.QueryRowContext(ctx, `SELECT u.session_cost FROM usage u
				JOIN messages m ON m.seq = u.message_id
				WHERE m.conversation_id = ? AND u.session_cost IS NOT NULL
				ORDER BY m.seq DESC LIMIT 1`, conversationID).Scan(&previous)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if previous.Valid && *usage.SessionCost >= previous.Float64 {
				difference := *usage.SessionCost - previous.Float64
				share = &difference
			}
		}
	}
	costKind := "unknown"
	if share != nil {
		costKind = "provider_api_equivalent_estimate"
	}
	row := observability.UsageRow{
		MessageID:            &messageID,
		Provider:             usage.Provider,
		Source:               &usage.Source,
		UncachedInput:        usage.Input,
		CacheRead:            usage.CacheRead,
		CacheWrite:           usage.CacheWrite,
		Output:               usage.Output,
		SessionCost:          usage.SessionCost,
		CostUSD:              share,
		CostKind:             costKind,
		NormalizationVersion: 1,
		Raw:                  "{}",
		CreatedAt:            utcNow(),
	}
	// A reply's usage takes the table's coverage.
	return row.Create(bind(tx).WithContext(ctx).Omit("coverage"))
}

// ChatUsage totals the stored usage of Director Chat replies per harness. It
// counts each reply once, because a reply has at most one usage row, and it
// never includes issue conversations, which are core turns with their own usage.
func (s *Store) ChatUsage(ctx context.Context) (chat.UsageSummary, error) {
	summary := chat.UsageSummary{Providers: []chat.ProviderUsage{}}
	rows, err := s.db.QueryContext(ctx, `SELECT provider, count(*),
		coalesce(sum(uncached_input), 0), coalesce(sum(cache_read), 0), coalesce(sum(cache_write), 0), coalesce(sum(output), 0),
		count(cost_usd_estimate), coalesce(sum(cost_usd_estimate), 0)
		FROM usage WHERE message_id IS NOT NULL GROUP BY provider ORDER BY provider`)
	if err != nil {
		return summary, fmt.Errorf("total chat usage: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var row chat.ProviderUsage
		if err := rows.Scan(&row.Provider, &row.Replies, &row.Input, &row.CacheRead, &row.CacheWrite, &row.Output,
			&row.CostReplies, &row.CostUSD); err != nil {
			return summary, err
		}
		summary.Providers = append(summary.Providers, row)
	}
	if err := rows.Err(); err != nil {
		return summary, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM messages m
		WHERE m.kind = 'CHAT' AND m.role = 'AGENT' AND NOT EXISTS (SELECT 1 FROM usage u WHERE u.message_id = m.seq)`).Scan(&summary.Unrecorded)
	return summary, err
}
