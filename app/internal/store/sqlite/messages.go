package sqlite

import (
	"context"
	"fmt"
	"strings"
	"time"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// directorUsername is the sender of the Director's messages; the issue-wide
// idempotency index applies to it only.
const directorUsername = "human"

func (s *Store) RequireRecipient(ctx context.Context, objectiveID, username string) error {
	found, err := runtimemodel.NewParticipantQuerySet(ctx, s.orm).GenerationEq(objectiveID).UsernameEq(username).Count()
	if err != nil {
		return err
	}
	if found == 0 {
		return store.ErrMissing
	}
	return nil
}

// mailOf converts a stored mail message.
func mailOf(row collmodel.Message, objectiveID string) (collaborationapi.Message, error) {
	message := collaborationapi.Message{Seq: row.Seq, ObjectiveID: objectiveID, From: row.FromUsername, To: row.ToUsername, Body: row.Body}
	if row.ID != nil {
		message.ID = *row.ID
	}
	return message, scanTime(&message.CreatedAt).Scan(row.CreatedAt)
}

func (s *Store) FindMessageReplay(ctx context.Context, objectiveID, from, key string) (collaborationapi.Message, string, error) {
	var row collmodel.Message
	err := collmodel.NewMessageQuerySet(ctx, s.orm).GenerationEq(objectiveID).FromUsernameEq(from).IdempotencyKeyEq(key).One(&row)
	if err != nil {
		return collaborationapi.Message{ObjectiveID: objectiveID, From: from}, "", missing(err)
	}
	message, err := mailOf(row, objectiveID)
	var digest string
	if row.BodySHA256 != nil {
		digest = *row.BodySHA256
	}
	return message, digest, err
}

// FindIssueMessageReplay implements store.Messages.
func (s *Store) FindIssueMessageReplay(ctx context.Context, issueUID, key string) (collaborationapi.Message, error) {
	message := collaborationapi.Message{From: directorUsername}
	err := s.queries.QueryRowContext(ctx, `SELECT m.seq, m.id, m.generation, m.to_username, m.body, m.created_at
		FROM messages m JOIN conversations c ON c.id = m.conversation_id
		WHERE c.ref_source = 'ISSUE' AND c.ref_id = ? AND m.from_username = ? AND m.idempotency_key = ?`, issueUID, directorUsername, key).
		Scan(&message.Seq, &message.ID, &message.ObjectiveID, &message.To, &message.Body, scanTime(&message.CreatedAt))
	return message, missing(err)
}

// InsertMessage records the conversation, type and attempt a message belongs
// to in the same statement that creates it, so the attribution is never
// revised. The conversation is the one of the issue that owns the generation.
// A Director message takes the attempt it names. An agent message takes the
// attempt of the turn that wrote it. A review's verdict is written with its
// notice, as columns of the message.
func (s *Store) InsertMessage(ctx context.Context, input store.MessageInsert) (int64, error) {
	m := input.Message
	var issueUID string
	var attempt int
	if input.Binding != nil {
		issueUID, attempt = input.Binding.IssueUID, input.Binding.Attempt
	}
	kind := collmodel.MessageMail
	var verdict, summary, verification *string
	if input.Review != nil {
		if input.TurnID == nil {
			return 0, fmt.Errorf("%w: a review needs the turn that recorded it", store.ErrMissing)
		}
		review := *input.Review
		kind = collmodel.MessageReview
		verdict, summary, verification = optional(string(review.Verdict)), &review.Summary, &review.Verification
	} else if strings.HasPrefix(input.Key, collmodel.HandoffKeyPrefix) {
		kind = collmodel.MessageHandoff
	}
	res, err := s.queries.ExecContext(ctx, `INSERT INTO messages(id, conversation_id, type, generation, execution_attempt_id, from_username,
		from_turn_id, to_username, body, body_sha256, idempotency_key, verdict, summary, verification, created_at)
		SELECT ?1, c.id, ?2, ?3,
			coalesce((SELECT ea.id FROM execution_attempts ea WHERE ea.execution_id = e.id AND ea.number = nullif(?4, 0)),
				(SELECT t.attempt_id FROM execution_turns t WHERE t.id = ?5)),
			?6, ?5, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14
		FROM executions e JOIN issues i ON i.id = e.issue_id JOIN conversations c ON c.ref_source = 'ISSUE' AND c.ref_id = i.uid
		WHERE e.id = (SELECT execution_id FROM execution_participants WHERE generation = ?3 LIMIT 1)
		  AND (?15 = '' OR i.uid = ?15)`,
		m.ID, kind, m.ObjectiveID, attempt, input.TurnID, m.From, m.To, m.Body, input.Digest, input.Key,
		verdict, summary, verification, m.CreatedAt.Format(time.RFC3339Nano), issueUID)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = fmt.Errorf("%w: no execution conversation holds the generation %q", store.ErrMissing, m.ObjectiveID)
		}
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) ReadCursor(ctx context.Context, participantID string) (int64, error) {
	var row runtimemodel.Participant
	err := runtimemodel.NewParticipantQuerySet(ctx, s.orm).IDEq(participantID).One(&row)
	return row.ReadSeq, missing(err)
}

func (s *Store) AdvanceReadCursor(ctx context.Context, participantID string, seq int64) error {
	_, err := s.queries.ExecContext(ctx, `UPDATE execution_participants SET read_seq = MAX(read_seq, ?) WHERE id = ?`, seq, participantID)
	return err
}

func (s *Store) ListInbox(ctx context.Context, principal runtimeapi.Principal, after int64, limit int) ([]collaborationapi.Message, error) {
	return s.listMail(ctx, principal.ObjectiveID, after, limit, func(qs collmodel.MessageQuerySet) collmodel.MessageQuerySet {
		return qs.FromUsernameNe(principal.Username).ToUsernameIn("", principal.Username)
	})
}

func (s *Store) ListMessages(ctx context.Context, objectiveID string, after int64, limit int) ([]collaborationapi.Message, error) {
	return s.listMail(ctx, objectiveID, after, limit, nil)
}

// listMail reads an execution's mailbox after a cursor, oldest first. The
// narrowing, when given, restricts it further.
func (s *Store) listMail(ctx context.Context, objectiveID string, after int64, limit int, narrow func(collmodel.MessageQuerySet) collmodel.MessageQuerySet) ([]collaborationapi.Message, error) {
	qs := collmodel.NewMessageQuerySet(ctx, s.orm).GenerationEq(objectiveID).SeqGt(after)
	if narrow != nil {
		qs = narrow(qs)
	}
	var rows []collmodel.Message
	if err := qs.OrderAscBySeq().Limit(limit).All(&rows); err != nil {
		return nil, err
	}
	var messages []collaborationapi.Message
	for _, row := range rows {
		message, err := mailOf(row, objectiveID)
		if err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	return messages, nil
}
