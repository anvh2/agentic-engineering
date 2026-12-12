package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	chat "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// maxChatMessages bounds one history read to the latest entries.
const maxChatMessages = 500

type queryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// chatAgent resolves the internal agent key; a console key has none.
func chatAgent(ctx context.Context, q queryRower, key chat.Key) (sql.NullInt64, error) {
	var id sql.NullInt64
	if key.AgentID == "" {
		return id, nil
	}
	err := q.QueryRowContext(ctx, "SELECT id FROM agents WHERE uid = ?", key.AgentID).Scan(&id)
	return id, missing(err)
}

func chatConversationID(ctx context.Context, q queryRower, key chat.Key) (int64, error) {
	agentID, err := chatAgent(ctx, q, key)
	if err != nil {
		return 0, err
	}
	var id int64
	err = q.QueryRowContext(ctx, `SELECT id FROM chat_conversations
		WHERE ifnull(agent_id, 0) = ? AND ifnull(harness, '') = ? AND ifnull(project_id, '') = ?`,
		agentID.Int64, key.Harness, key.ProjectID).Scan(&id)
	return id, missing(err)
}

// ensureChatConversation returns the conversation's id, creating it first.
func ensureChatConversation(ctx context.Context, tx *sql.Tx, key chat.Key) (int64, error) {
	id, err := chatConversationID(ctx, tx, key)
	if !errors.Is(err, store.ErrMissing) {
		return id, err
	}
	agentID, err := chatAgent(ctx, tx, key)
	if err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO chat_conversations(agent_id, harness, project_id, created_at, updated_at)
		VALUES (?, nullif(?, ''), nullif(?, ''), ?, ?)`, agentID, key.Harness, key.ProjectID, utcNow(), utcNow())
	if err != nil {
		return 0, fmt.Errorf("create chat conversation: %w", err)
	}
	return result.LastInsertId()
}

// ChatConversation returns the stored conversation, empty when nothing was said.
func (s *Coordination) ChatConversation(ctx context.Context, key chat.Key) (chat.Conversation, error) {
	return s.chatConversation(ctx, key, `SELECT role, author, body, blocks, error, created_at FROM (
		SELECT seq, role, author, body, blocks, error, created_at FROM chat_messages
		WHERE conversation_id = ? ORDER BY seq DESC LIMIT ?) ORDER BY seq`, maxChatMessages)
}

// ChatRecollection returns the stored conversation as an agent is reminded of
// it: each text without the space around it and cut to bodyLimit characters,
// and no tool output. A conversation can hold megabytes of output, and a
// reminder uses none of it.
func (s *Coordination) ChatRecollection(ctx context.Context, key chat.Key, bodyLimit int) (chat.Conversation, error) {
	return s.chatConversation(ctx, key, `SELECT role, author, body, '[]', error, created_at FROM (
		SELECT seq, role, author, substr(trim(body, ' ' || char(9, 10, 13)), 1, ?3) AS body, error, created_at FROM chat_messages
		WHERE conversation_id = ?1 ORDER BY seq DESC LIMIT ?2) ORDER BY seq`, maxChatMessages, bodyLimit)
}

// chatConversation reads a conversation with the given query of its messages,
// whose first argument is the conversation's id.
func (s *Coordination) chatConversation(ctx context.Context, key chat.Key, query string, args ...any) (chat.Conversation, error) {
	conversation := chat.Conversation{
		Key:         key,
		LastSession: json.RawMessage("{}"),
		Messages:    []chat.Message{},
	}
	id, err := chatConversationID(ctx, s.db, key)
	if errors.Is(err, store.ErrMissing) {
		return conversation, nil
	}
	if err != nil {
		return conversation, err
	}
	var session string
	err = s.db.QueryRowContext(ctx, "SELECT repository_dir, last_session FROM chat_conversations WHERE id = ?", id).
		Scan(&conversation.RepositoryDir, &session)
	if err != nil {
		return conversation, err
	}
	conversation.LastSession = json.RawMessage(session)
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
func (s *Coordination) AppendChatMessages(ctx context.Context, key chat.Key, messages ...chat.Message) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		id, err := ensureChatConversation(ctx, tx, key)
		if err != nil {
			return err
		}
		for _, message := range messages {
			blocks, err := json.Marshal(append([]chat.Block{}, message.Blocks...))
			if err != nil {
				return err
			}
			inserted, err := tx.ExecContext(ctx, `INSERT INTO chat_messages(conversation_id, seq, role, author, body, blocks, error, created_at)
				VALUES (?, (SELECT coalesce(max(seq), 0) + 1 FROM chat_messages WHERE conversation_id = ?), ?, ?, ?, ?, ?, ?)`,
				id, id, message.Role, message.Author, message.Body, string(blocks), message.Error, utcNow())
			if err != nil {
				return err
			}
			if message.Usage == nil {
				continue
			}
			messageID, err := inserted.LastInsertId()
			if err != nil {
				return err
			}
			if err := saveChatUsage(ctx, tx, id, messageID, *message.Usage); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE chat_conversations SET updated_at = ? WHERE id = ?", utcNow(), id)
		return err
	})
}

// SaveChatSession records what the harness last reported about its session.
func (s *Coordination) SaveChatSession(ctx context.Context, key chat.Key, session json.RawMessage) error {
	return s.updateChatConversation(ctx, key, "UPDATE chat_conversations SET last_session = ?, updated_at = ? WHERE id = ?", string(session))
}

// SaveChatRepository records the chosen working directory.
func (s *Coordination) SaveChatRepository(ctx context.Context, key chat.Key, directory string) error {
	return s.updateChatConversation(ctx, key, "UPDATE chat_conversations SET repository_dir = ?, updated_at = ? WHERE id = ?", directory)
}

func (s *Coordination) updateChatConversation(ctx context.Context, key chat.Key, statement, value string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		id, err := ensureChatConversation(ctx, tx, key)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, statement, value, utcNow(), id)
		return err
	})
}

// SelectedProject returns the project the Director last selected, "" if none.
func (s *Coordination) SelectedProject(ctx context.Context) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM desktop_preferences WHERE name = 'SELECTED_PROJECT'").Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

// SaveSelectedProject records the Director's project selection.
func (s *Coordination) SaveSelectedProject(ctx context.Context, project string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO desktop_preferences(name, value) VALUES ('SELECTED_PROJECT', ?)
		ON CONFLICT(name) DO UPDATE SET value = excluded.value`, project)
	return err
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
	_, err := tx.ExecContext(ctx, `INSERT INTO chat_usage(message_id, provider, source, input_tokens, cache_read, cache_write,
		output_tokens, cost_cumulative, cost_usd_estimate, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		messageID, usage.Provider, usage.Source, usage.Input, usage.CacheRead, usage.CacheWrite, usage.Output,
		usage.SessionCost, share, utcNow())
	return err
}

// ChatUsage totals the stored usage of Director Chat replies per harness. It
// counts each reply once, because a reply has at most one usage row, and it
// never includes issue conversations, which are core turns with their own usage.
func (s *Coordination) ChatUsage(ctx context.Context) (chat.UsageSummary, error) {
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
