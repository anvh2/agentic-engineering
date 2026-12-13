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

// chatScope names what a chat is about: an agent's uid, or a harness console.
func chatScope(key chat.Key) (source, ref string) {
	if key.AgentID != "" {
		return "AGENT", key.AgentID
	}
	return "HARNESS", key.Harness
}

// chatProject resolves the project of a key, nil when the key has none.
func chatProject(ctx context.Context, db queryer, key chat.Key) (*int64, error) {
	if key.ProjectID == "" {
		return nil, nil
	}
	var id int64
	err := db.QueryRowContext(ctx, `SELECT id FROM projects WHERE uid = ?`, key.ProjectID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrMissing
	}
	if err != nil {
		return nil, fmt.Errorf("find project: %w", err)
	}
	return &id, nil
}

// chatConversationID finds the conversation of a key. The condition matches
// the unique index over the scope, which treats an absent project as none.
func chatConversationID(ctx context.Context, db queryer, key chat.Key) (int64, error) {
	project, err := chatProject(ctx, db, key)
	if err != nil {
		return 0, err
	}
	var scope int64
	if project != nil {
		scope = *project
	}
	source, ref := chatScope(key)
	var id int64
	err = db.QueryRowContext(ctx, `SELECT id FROM conversations
		WHERE ref_source = ? AND ref_id = ? AND ifnull(project_id, 0) = ?`, source, ref, scope).Scan(&id)
	return id, missing(err)
}

// ensureChatConversation returns the conversation's id, creating it first.
func ensureChatConversation(ctx context.Context, tx *sql.Tx, key chat.Key) (int64, error) {
	id, err := chatConversationID(ctx, tx, key)
	if !errors.Is(err, store.ErrMissing) {
		return id, err
	}
	project, err := chatProject(ctx, tx, key)
	if err != nil {
		return 0, err
	}
	source, ref := chatScope(key)
	if source == "AGENT" {
		var known int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM agents WHERE uid = ?`, ref).Scan(&known); err != nil {
			return 0, err
		}
		if known == 0 {
			return 0, store.ErrMissing
		}
	}
	now := utcNow()
	res, err := tx.ExecContext(ctx, `INSERT INTO conversations(ref_source, ref_id, project_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)`, source, ref, project, now, now)
	if err != nil {
		return 0, fmt.Errorf("create chat conversation: %w", err)
	}
	return res.LastInsertId()
}

// ChatConversation returns the stored conversation, empty when nothing was said.
func (s *Store) ChatConversation(ctx context.Context, key chat.Key) (chat.Conversation, error) {
	return s.chatConversation(ctx, key, `SELECT type, from_username, body, blocks, error, created_at FROM (
		SELECT seq, type, from_username, body, blocks, error, created_at FROM messages
		WHERE conversation_id = ? ORDER BY seq DESC LIMIT ?) ORDER BY seq`, maxChatMessages)
}

// ChatRecollection returns the stored conversation as an agent is reminded of
// it: each text without the space around it and cut to bodyLimit characters,
// and no tool output. A conversation can hold megabytes of output, and a
// reminder uses none of it.
func (s *Store) ChatRecollection(ctx context.Context, key chat.Key, bodyLimit int) (chat.Conversation, error) {
	return s.chatConversation(ctx, key, `SELECT type, from_username, body, '[]', error, created_at FROM (
		SELECT seq, type, from_username, substr(trim(body, ' ' || char(9, 10, 13)), 1, ?3) AS body, error, created_at FROM messages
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
	id, err := chatConversationID(ctx, s.db, key)
	if errors.Is(err, store.ErrMissing) {
		return conversation, nil
	}
	if err != nil {
		return conversation, err
	}
	var directory, session sql.NullString
	err = s.db.QueryRowContext(ctx, `SELECT json_extract(state, '$.repositoryDir'), json_extract(state, '$.lastSession')
		FROM conversations WHERE id = ?`, id).Scan(&directory, &session)
	if err != nil {
		return conversation, err
	}
	conversation.RepositoryDir = directory.String
	if session.Valid {
		conversation.LastSession = json.RawMessage(session.String)
	}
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
		id, err := ensureChatConversation(ctx, tx, key)
		if err != nil {
			return err
		}
		for _, message := range messages {
			blocks, err := json.Marshal(append([]chat.Block{}, message.Blocks...))
			if err != nil {
				return err
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO messages(conversation_id, type, from_username, body, blocks, error, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)`, id, string(message.Role), message.Author, message.Body, string(blocks), message.Error, utcNow())
			if err != nil {
				return err
			}
			if message.Usage == nil {
				continue
			}
			seq, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if err := saveChatUsage(ctx, tx, id, seq, *message.Usage); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE conversations SET updated_at = ? WHERE id = ?`, utcNow(), id)
		return err
	})
}

// SaveChatSession records what the harness last reported about its session.
func (s *Store) SaveChatSession(ctx context.Context, key chat.Key, session json.RawMessage) error {
	return s.updateChatState(ctx, key, `$.lastSession`, `json(?)`, string(session))
}

// SaveChatRepository records the chosen working directory.
func (s *Store) SaveChatRepository(ctx context.Context, key chat.Key, directory string) error {
	return s.updateChatState(ctx, key, `$.repositoryDir`, `?`, directory)
}

// updateChatState sets one member of the conversation's state document.
func (s *Store) updateChatState(ctx context.Context, key chat.Key, path, value string, argument string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		id, err := ensureChatConversation(ctx, tx, key)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE conversations SET state = json_set(state, ?, `+value+`), updated_at = ? WHERE id = ?`,
			path, argument, utcNow(), id)
		return err
	})
}

// saveChatUsage stores what the harness reported for one reply, in the
// reply's own transaction. The harness reports its session cost cumulatively,
// so a reply's share is the difference to the previous reply of the same live
// session. When no earlier figure exists, or the counter went down, the share
// is unknown and stays NULL: it is never guessed and never zero.
func saveChatUsage(ctx context.Context, tx *sql.Tx, conversationID, messageSeq int64, usage chat.Usage) error {
	var share *float64
	var cumulative string
	if usage.SessionCost != nil {
		document, err := json.Marshal(map[string]float64{"costUsd": *usage.SessionCost})
		if err != nil {
			return err
		}
		cumulative = string(document)
		if !usage.SessionReused {
			share = usage.SessionCost
		} else {
			var previous sql.NullFloat64
			err := tx.QueryRowContext(ctx, `SELECT json_extract(u.cumulative, '$.costUsd') FROM usage u
				JOIN messages m ON m.seq = u.message_seq
				WHERE m.conversation_id = ? AND json_extract(u.cumulative, '$.costUsd') IS NOT NULL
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
	costKind := "UNKNOWN"
	if share != nil {
		costKind = "HARNESS_REPORTED"
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO usage(message_seq, provider, uncached_input, cache_read, cache_write, output,
		cost_usd_estimate, cost_kind, cumulative, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		messageSeq, usage.Provider, usage.Input, usage.CacheRead, usage.CacheWrite, usage.Output,
		share, costKind, cumulative, utcNow())
	return err
}

// ChatUsage totals the stored usage of Director Chat replies per harness. It
// counts each reply once, because a reply has at most one usage row, and it
// never includes issue conversations, which are core turns with their own usage.
func (s *Store) ChatUsage(ctx context.Context) (chat.UsageSummary, error) {
	summary := chat.UsageSummary{Providers: []chat.ProviderUsage{}}
	rows, err := s.db.QueryContext(ctx, `SELECT provider, count(*),
		coalesce(sum(uncached_input), 0), coalesce(sum(cache_read), 0), coalesce(sum(cache_write), 0), coalesce(sum(output), 0),
		count(cost_usd_estimate), coalesce(sum(cost_usd_estimate), 0)
		FROM usage WHERE message_seq IS NOT NULL GROUP BY provider ORDER BY provider`)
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
		WHERE m.type = 'AGENT' AND NOT EXISTS (SELECT 1 FROM usage u WHERE u.message_seq = m.seq)`).Scan(&summary.Unrecorded)
	return summary, err
}
