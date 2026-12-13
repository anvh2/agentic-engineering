package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"

	"gorm.io/gorm"

	chat "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// maxChatMessages bounds one history read to the latest entries.
const maxChatMessages = 500

// chatScope names what a chat is about: an agent's uid, or a harness console.
func chatScope(key chatapi.Key) (source, ref string) {
	if key.AgentID != "" {
		return "AGENT", key.AgentID
	}
	return "HARNESS", key.Harness
}

// chatProject resolves the project of a key, nil when the key has none.
func chatProject(ctx context.Context, db *gorm.DB, key chatapi.Key) (*int64, error) {
	if key.ProjectID == "" {
		return nil, nil
	}
	var project projectmodel.Project
	err := projectmodel.NewProjectQuerySet(ctx, db).UIDEq(key.ProjectID).One(&project)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, store.ErrMissing
	}
	if err != nil {
		return nil, fmt.Errorf("find project: %w", err)
	}
	return &project.ID, nil
}

// findChatConversation finds the conversation of a key. The conditions match
// the unique index over the scope, which treats an absent project as none.
func findChatConversation(ctx context.Context, db *gorm.DB, key chatapi.Key) (collmodel.Conversation, error) {
	project, err := chatProject(ctx, db, key)
	if err != nil {
		return collmodel.Conversation{}, err
	}
	source, ref := chatScope(key)
	qs := collmodel.NewConversationQuerySet(ctx, db).RefSourceEq(source).RefIDEq(ref)
	if project == nil {
		qs = qs.ProjectIDIsNull()
	} else {
		qs = qs.ProjectIDEq(*project)
	}
	var record collmodel.Conversation
	return record, missing(qs.One(&record))
}

// ensureChatConversation returns the conversation's id, creating it first.
func ensureChatConversation(ctx context.Context, tx *sql.Tx, key chatapi.Key) (int64, error) {
	db := bind(tx)
	found, err := findChatConversation(ctx, db, key)
	if !errors.Is(err, store.ErrMissing) {
		return found.ID, err
	}
	project, err := chatProject(ctx, db, key)
	if err != nil {
		return 0, err
	}
	source, ref := chatScope(key)
	if source == "AGENT" {
		known, err := teammodel.NewAgentQuerySet(ctx, db).UIDEq(ref).Count()
		if err != nil {
			return 0, err
		}
		if known == 0 {
			return 0, store.ErrMissing
		}
	}
	now := utcNow()
	record := collmodel.Conversation{RefSource: source, RefID: ref, ProjectID: project, State: "{}", CreatedAt: now, UpdatedAt: now}
	if err := record.Create(db.WithContext(ctx)); err != nil {
		return 0, fmt.Errorf("create chat conversation: %w", err)
	}
	return record.ID, nil
}

// chatState is the part of a conversation's state document the application reads.
type chatState struct {
	RepositoryDir string          `json:"repositoryDir"`
	LastSession   json.RawMessage `json:"lastSession"`
}

// ChatConversation returns the stored conversation, empty when nothing was said.
func (s *Store) ChatConversation(ctx context.Context, key chatapi.Key) (chatapi.Conversation, error) {
	return s.chatConversation(ctx, key, func(id int64) ([]chatapi.Message, error) {
		var records []collmodel.Message
		err := collmodel.NewMessageQuerySet(ctx, s.orm).ConversationIDEq(id).OrderDescBySeq().Limit(maxChatMessages).All(&records)
		if err != nil {
			return nil, err
		}
		slices.Reverse(records)
		messages := make([]chatapi.Message, 0, len(records))
		for _, record := range records {
			message := chatapi.Message{Role: chat.Role(record.Type), Author: record.FromUsername, Body: record.Body, Error: record.Error, At: record.CreatedAt}
			if err := json.Unmarshal([]byte(record.Blocks), &message.Blocks); err != nil {
				return nil, fmt.Errorf("decode chat blocks: %w", err)
			}
			messages = append(messages, message)
		}
		return messages, nil
	})
}

// ChatRecollection returns the stored conversation as an agent is reminded of
// it: each text without the space around it and cut to bodyLimit characters,
// and no tool output. A conversation can hold megabytes of output, and a
// reminder uses none of it, so the database cuts the text and the blocks are
// never read. A query set would load every column of every message.
func (s *Store) ChatRecollection(ctx context.Context, key chatapi.Key, bodyLimit int) (chatapi.Conversation, error) {
	return s.chatConversation(ctx, key, func(id int64) ([]chatapi.Message, error) {
		rows, err := s.db.QueryContext(ctx, `SELECT type, from_username, body, error, created_at FROM (
			SELECT seq, type, from_username, substr(trim(body, ' ' || char(9, 10, 13)), 1, ?3) AS body, error, created_at FROM messages
			WHERE conversation_id = ?1 ORDER BY seq DESC LIMIT ?2) ORDER BY seq`, id, maxChatMessages, bodyLimit)
		if err != nil {
			return nil, err
		}
		messages := []chatapi.Message{}
		for rows.Next() {
			var message chatapi.Message
			if err := rows.Scan(&message.Role, &message.Author, &message.Body, &message.Error, &message.At); err != nil {
				return nil, finishRows(rows, "read chat messages", err)
			}
			messages = append(messages, message)
		}
		return messages, finishRows(rows, "close chat messages", rows.Err())
	})
}

// chatConversation reads a conversation with the messages the loader reads for
// the conversation's id.
func (s *Store) chatConversation(ctx context.Context, key chatapi.Key, load func(id int64) ([]chatapi.Message, error)) (chatapi.Conversation, error) {
	conversation := chatapi.Conversation{
		Key:         key,
		LastSession: json.RawMessage("{}"),
		Messages:    []chatapi.Message{},
	}
	record, err := findChatConversation(ctx, s.orm, key)
	if errors.Is(err, store.ErrMissing) {
		return conversation, nil
	}
	if err != nil {
		return conversation, err
	}
	var state chatState
	if err := json.Unmarshal([]byte(record.State), &state); err != nil {
		return conversation, fmt.Errorf("decode chat state: %w", err)
	}
	conversation.RepositoryDir = state.RepositoryDir
	// An absent member and a JSON null both leave the default.
	if len(state.LastSession) > 0 && string(state.LastSession) != "null" {
		conversation.LastSession = state.LastSession
	}
	messages, err := load(record.ID)
	if err != nil {
		return conversation, err
	}
	conversation.Messages = messages
	return conversation, nil
}

// AppendChatMessages stores entries in order, in one transaction.
func (s *Store) AppendChatMessages(ctx context.Context, key chatapi.Key, messages ...chatapi.Message) error {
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
			record := collmodel.Message{
				ConversationID: id,
				Type:           string(message.Role),
				FromUsername:   message.Author,
				Body:           message.Body,
				Blocks:         string(blocks),
				Error:          message.Error,
				Deliveries:     "[]",
				CreatedAt:      utcNow(),
			}
			if err := record.Create(bind(tx).WithContext(ctx)); err != nil {
				return err
			}
			if message.Usage == nil {
				continue
			}
			if err := saveChatUsage(ctx, tx, id, record.Seq, *message.Usage); err != nil {
				return err
			}
		}
		return collmodel.NewConversationQuerySet(ctx, bind(tx)).IDEq(id).GetUpdater().SetUpdatedAt(utcNow()).Update()
	})
}

// SaveChatSession records what the harness last reported about its session.
func (s *Store) SaveChatSession(ctx context.Context, key chatapi.Key, session json.RawMessage) error {
	return s.updateChatState(ctx, key, `$.lastSession`, `json(?)`, string(session))
}

// SaveChatRepository records the chosen working directory.
func (s *Store) SaveChatRepository(ctx context.Context, key chatapi.Key, directory string) error {
	return s.updateChatState(ctx, key, `$.repositoryDir`, `?`, directory)
}

// updateChatState sets one member of the conversation's state document.
func (s *Store) updateChatState(ctx context.Context, key chatapi.Key, path, value string, argument string) error {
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
func saveChatUsage(ctx context.Context, tx *sql.Tx, conversationID, messageSeq int64, usage chatapi.Usage) error {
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
	row := observability.Usage{
		MessageSeq:      &messageSeq,
		Provider:        usage.Provider,
		UncachedInput:   usage.Input,
		CacheRead:       usage.CacheRead,
		CacheWrite:      usage.CacheWrite,
		Output:          usage.Output,
		CostUSDEstimate: share,
		CostKind:        costKind,
		Raw:             "{}",
		Cumulative:      cumulative,
		Coverage:        observability.UsageCoverageComplete,
		CreatedAt:       utcNow(),
	}
	return row.Create(bind(tx).WithContext(ctx))
}

// ChatUsage totals the stored usage of Director Chat replies per harness. It
// counts each reply once, because a reply has at most one usage row, and it
// never includes issue conversations, which are core turns with their own usage.
func (s *Store) ChatUsage(ctx context.Context) (chatapi.UsageSummary, error) {
	summary := chatapi.UsageSummary{Providers: []chatapi.ProviderUsage{}}
	rows, err := s.db.QueryContext(ctx, `SELECT provider, count(*),
		coalesce(sum(uncached_input), 0), coalesce(sum(cache_read), 0), coalesce(sum(cache_write), 0), coalesce(sum(output), 0),
		count(cost_usd_estimate), coalesce(sum(cost_usd_estimate), 0)
		FROM usage WHERE message_seq IS NOT NULL GROUP BY provider ORDER BY provider`)
	if err != nil {
		return summary, fmt.Errorf("total chat usage: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var row chatapi.ProviderUsage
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
