package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"

	chat "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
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

// chatProject resolves the project of a key, nil when the key has none.
func chatProject(ctx context.Context, db *gorm.DB, key chat.Key) (*int64, error) {
	if key.ProjectID == "" {
		return nil, nil
	}
	var project projectmodel.ProjectRecord
	err := projectmodel.NewProjectRecordQuerySet(ctx, db).UIDEq(key.ProjectID).One(&project)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, store.ErrMissing
	}
	if err != nil {
		return nil, fmt.Errorf("find project: %w", err)
	}
	return &project.ID, nil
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
	projectID, err := chatProject(ctx, db, key)
	if err != nil {
		return 0, err
	}
	var project int64
	if projectID != nil {
		project = *projectID
	}
	var row collmodel.ChatConversationRow
	err = db.WithContext(ctx).Select("id").
		Where("ifnull(agent_id, 0) = ? AND ifnull(harness, '') = ? AND ifnull(project_id, 0) = ?",
			agent, key.Harness, project).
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
	projectID, err := chatProject(ctx, db, key)
	if err != nil {
		return 0, err
	}
	now := utcNow()
	row := collmodel.ChatConversationRow{
		AgentID:   agentID,
		Harness:   optional(key.Harness),
		ProjectID: projectID,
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
		SELECT seq, role, author, body, blocks, error, created_at FROM chat_messages
		WHERE conversation_id = ? ORDER BY seq DESC LIMIT ?) ORDER BY seq`, maxChatMessages)
}

// ChatRecollection returns the stored conversation as an agent is reminded of
// it: each text without the space around it and cut to bodyLimit characters,
// and no tool output. A conversation can hold megabytes of output, and a
// reminder uses none of it.
func (s *Store) ChatRecollection(ctx context.Context, key chat.Key, bodyLimit int) (chat.Conversation, error) {
	return s.chatConversation(ctx, key, `SELECT role, author, body, '[]', error, created_at FROM (
		SELECT seq, role, author, substr(trim(body, ' ' || char(9, 10, 13)), 1, ?3) AS body, error, created_at FROM chat_messages
		WHERE conversation_id = ?1 ORDER BY seq DESC LIMIT ?2) ORDER BY seq`, maxChatMessages, bodyLimit)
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
	var row collmodel.ChatConversationRow
	if err := collmodel.NewChatConversationRowQuerySet(ctx, s.orm).IDEq(id).One(&row); err != nil {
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
			var last collmodel.ChatMessageRow
			err = collmodel.NewChatMessageRowQuerySet(ctx, db).ConversationIDEq(id).OrderDescBySeq().One(&last)
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			row := collmodel.ChatMessageRow{
				ConversationID: id,
				Seq:            last.Seq + 1,
				Role:           string(message.Role),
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
			if err := saveChatUsage(ctx, tx, id, row.ID, *message.Usage); err != nil {
				return err
			}
		}
		return collmodel.NewChatConversationRowQuerySet(ctx, db).IDEq(id).GetUpdater().SetUpdatedAt(utcNow()).Update()
	})
}

// SaveChatSession records what the harness last reported about its session.
func (s *Store) SaveChatSession(ctx context.Context, key chat.Key, session json.RawMessage) error {
	return s.updateChatConversation(ctx, key, func(u collmodel.ChatConversationRowUpdater) collmodel.ChatConversationRowUpdater {
		return u.SetLastSession(string(session))
	})
}

// SaveChatRepository records the chosen working directory.
func (s *Store) SaveChatRepository(ctx context.Context, key chat.Key, directory string) error {
	return s.updateChatConversation(ctx, key, func(u collmodel.ChatConversationRowUpdater) collmodel.ChatConversationRowUpdater {
		return u.SetRepositoryDir(directory)
	})
}

func (s *Store) updateChatConversation(ctx context.Context, key chat.Key,
	set func(collmodel.ChatConversationRowUpdater) collmodel.ChatConversationRowUpdater) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		id, err := ensureChatConversation(ctx, db, key)
		if err != nil {
			return err
		}
		updater := collmodel.NewChatConversationRowQuerySet(ctx, db).IDEq(id).GetUpdater()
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
			err := tx.QueryRowContext(ctx, `SELECT u.cost_cumulative FROM chat_usage u
				JOIN chat_messages m ON m.id = u.message_id
				WHERE m.conversation_id = ? AND u.cost_cumulative IS NOT NULL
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
	row := collmodel.ChatUsageRow{
		MessageID:       messageID,
		Provider:        usage.Provider,
		Source:          usage.Source,
		InputTokens:     usage.Input,
		CacheRead:       usage.CacheRead,
		CacheWrite:      usage.CacheWrite,
		OutputTokens:    usage.Output,
		CostCumulative:  usage.SessionCost,
		CostUSDEstimate: share,
		CreatedAt:       utcNow(),
	}
	return row.Create(bind(tx).WithContext(ctx))
}

// ChatUsage totals the stored usage of Director Chat replies per harness. It
// counts each reply once, because a reply has at most one usage row, and it
// never includes issue conversations, which are core turns with their own usage.
func (s *Store) ChatUsage(ctx context.Context) (chat.UsageSummary, error) {
	summary := chat.UsageSummary{Providers: []chat.ProviderUsage{}}
	rows, err := s.db.QueryContext(ctx, `SELECT provider, count(*),
		coalesce(sum(input_tokens), 0), coalesce(sum(cache_read), 0), coalesce(sum(cache_write), 0), coalesce(sum(output_tokens), 0),
		count(cost_usd_estimate), coalesce(sum(cost_usd_estimate), 0)
		FROM chat_usage GROUP BY provider ORDER BY provider`)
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
	err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM chat_messages m
		WHERE m.role = 'AGENT' AND NOT EXISTS (SELECT 1 FROM chat_usage u WHERE u.message_id = m.id)`).Scan(&summary.Unrecorded)
	return summary, err
}
