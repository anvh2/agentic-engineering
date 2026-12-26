package sqlite

import (
	"context"
	"database/sql"
	"slices"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// agentMessages narrows a message query to direct agent conversations, the
// only ones objective notes and their carriers are written in.
const agentMessages = `conversation_id IN (SELECT id FROM conversations WHERE type = 'AGENT') AND json_valid(metadata)`

// RecordNote appends a note to the primary conversation of an objective,
// unless one with the same key is already stored in any conversation. It
// reports whether it wrote one; an objective without a conversation gets
// none. The conversation is read, checked and written in one transaction, so
// a repeated notification, a restart or a move never writes a note twice.
func (s *Store) RecordNote(ctx context.Context, objectiveID int64, note models.Message) (bool, error) {
	if note.Metadata.ObjectiveEvent == nil || note.Metadata.ObjectiveEvent.Key == "" {
		return false, store.ErrStale
	}
	written := false
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var objective models.Objective
		if err := models.NewObjectiveQuerySet(ctx, db).IDEq(objectiveID).One(&objective); err != nil {
			return missing(err)
		}
		if objective.ConversationID == nil {
			return nil
		}
		var n int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE `+agentMessages+`
			AND json_extract(metadata, '$.plan_event.key') = ?`, note.Metadata.ObjectiveEvent.Key).Scan(&n)
		if err != nil || n > 0 {
			return err
		}
		now := time.Now().UTC()
		note.ID, note.ConversationID, note.CreatedAt, note.UpdatedAt = 0, *objective.ConversationID, now, now
		if err := note.Create(db.WithContext(ctx)); err != nil {
			return err
		}
		written = true
		return nil
	})
	return written, err
}

// ObjectiveNotes lists, oldest first, the latest notes of the objective with
// UID uid, in whichever conversation each is stored.
func (s *Store) ObjectiveNotes(ctx context.Context, uid string, limit int) ([]models.Message, error) {
	var messages []models.Message
	err := s.orm.WithContext(ctx).Raw(`SELECT * FROM messages WHERE `+agentMessages+`
		AND instr(json_extract(metadata, '$.plan_event.key'), ?) = 1 ORDER BY id DESC LIMIT ?`, uid+":", limit).Scan(&messages).Error
	if err != nil {
		return nil, err
	}
	slices.Reverse(messages)
	return messages, nil
}

// NoteCarriers lists, oldest first, the latest prompts that carried notes of
// the objective with UID uid, in whichever conversation each is stored, with
// the error of the agent reply that followed each one there.
func (s *Store) NoteCarriers(ctx context.Context, uid string, limit int) ([]api.Carrier, error) {
	var replies []struct {
		ID         int64
		ReplyError string
	}
	err := s.orm.WithContext(ctx).Raw(`SELECT m.id, coalesce((SELECT CASE WHEN json_valid(r.metadata) THEN json_extract(r.metadata, '$.error') END
			FROM messages r WHERE r.conversation_id = m.conversation_id AND r.id > m.id AND r.sender_type = 'AGENT' ORDER BY r.id LIMIT 1), '') AS reply_error
		FROM messages m WHERE `+agentMessages+`
			AND EXISTS (SELECT 1 FROM json_each(m.metadata, '$.follow_up.carries') c WHERE instr(c.value, ?) = 1)
		ORDER BY m.id DESC LIMIT ?`, uid+":", limit).Scan(&replies).Error
	if err != nil || len(replies) == 0 {
		return nil, err
	}
	ids := make([]int64, len(replies))
	failed := make(map[int64]string, len(replies))
	for i, reply := range replies {
		ids[i], failed[reply.ID] = reply.ID, reply.ReplyError
	}
	var messages []models.Message
	if err := models.NewMessageQuerySet(ctx, s.orm).IDIn(ids...).OrderAscByID().All(&messages); err != nil {
		return nil, err
	}
	carriers := make([]api.Carrier, 0, len(messages))
	for _, message := range messages {
		if f := message.Metadata.FollowUp; f != nil {
			carriers = append(carriers, api.Carrier{FollowUp: *f, At: message.CreatedAt, ReplyError: failed[message.ID]})
		}
	}
	return carriers, nil
}
