package sqlite

import (
	"context"
	"fmt"
	"strings"
	"time"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// directorUsername is the sender of the Director's messages; the issue-wide
// idempotency index applies to it only.
const directorUsername = "human"

func (s *Store) RequireRecipient(ctx context.Context, objectiveID, username string) error {
	found, err := runtimemodel.NewParticipantRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).UsernameEq(username).Count()
	if err != nil {
		return err
	}
	if found == 0 {
		return store.ErrMissing
	}
	return nil
}

func (s *Store) FindMessageReplay(ctx context.Context, objectiveID, from, key string) (collmodel.Message, string, error) {
	var row collmodel.MessageRow
	err := collmodel.NewMessageRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).FromUsernameEq(from).
		IdempotencyKeyEq(key).KindNe(collmodel.MessageChat).One(&row)
	if err != nil {
		return collmodel.Message{ObjectiveID: objectiveID, From: from}, "", missing(err)
	}
	message, err := mailOf(objectiveID, row)
	return message, row.BodySHA256, err
}

func mailOf(objectiveID string, row collmodel.MessageRow) (collmodel.Message, error) {
	created, err := parseTS(row.CreatedAt)
	if err != nil {
		return collmodel.Message{}, err
	}
	return collmodel.Message{
		Seq:         row.Seq,
		ID:          row.ID,
		ObjectiveID: objectiveID,
		From:        row.FromUsername,
		To:          row.ToUsername,
		Body:        row.Body,
		CreatedAt:   created,
	}, nil
}

// FindIssueMessageReplay implements store.Messages.
func (s *Store) FindIssueMessageReplay(ctx context.Context, issueUID, key string) (collmodel.Message, error) {
	message := collmodel.Message{From: directorUsername}
	err := s.queries.QueryRowContext(ctx, `SELECT m.seq, m.id, m.generation, m.to_username, m.body, m.created_at
		FROM messages m JOIN conversations c ON c.id = m.conversation_id JOIN issues i ON i.id = c.issue_id
		WHERE i.uid = ? AND m.from_username = ? AND m.idempotency_key = ? AND m.kind <> 'CHAT'`, issueUID, directorUsername, key).
		Scan(&message.Seq, &message.ID, &message.ObjectiveID, &message.To, &message.Body, scanTime(&message.CreatedAt))
	return message, missing(err)
}

// InsertMessage records the conversation, kind and attempt a message belongs
// to in the same statement that creates it, so the attribution is never
// revised. The conversation is the one of the issue that owns the generation.
// A Director message takes the attempt it names. An agent message takes the
// attempt of the turn that wrote it.
func (s *Store) InsertMessage(ctx context.Context, input collmodel.MessageInsert) (int64, error) {
	m := input.Message
	var issueUID string
	var attempt int
	if input.Binding != nil {
		issueUID, attempt = input.Binding.IssueUID, input.Binding.Attempt
	}
	kind, verdict, summary, verification := collmodel.MessageMail, any(nil), "", ""
	if input.Review != nil {
		kind, verdict, summary, verification = collmodel.MessageReview, string(input.Review.Verdict), input.Review.Summary, input.Review.Verification
	} else if strings.HasPrefix(input.Key, collmodel.HandoffKeyPrefix) {
		kind = collmodel.MessageHandoff
	}
	res, err := s.queries.ExecContext(ctx, `INSERT INTO messages(id, conversation_id, kind, generation, execution_attempt_id, from_username,
		from_turn_id, to_username, body, body_sha256, idempotency_key, verdict, summary, verification, created_at)
		SELECT ?1, c.id, ?2, ?3,
			coalesce((SELECT ea.id FROM execution_attempts ea WHERE ea.execution_id = e.id AND ea.number = nullif(?4, 0)),
				(SELECT t.attempt_id FROM execution_turns t WHERE t.id = ?5)),
			?6, ?5, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14
		FROM executions e JOIN issues i ON i.id = e.issue_id JOIN conversations c ON c.issue_id = e.issue_id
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
	var row runtimemodel.ParticipantRow
	err := runtimemodel.NewParticipantRowQuerySet(ctx, s.orm).IDEq(participantID).One(&row)
	return row.ReadSeq, missing(err)
}

func (s *Store) AdvanceReadCursor(ctx context.Context, participantID string, seq int64) error {
	_, err := s.queries.ExecContext(ctx, `UPDATE execution_participants SET read_seq = MAX(read_seq, ?) WHERE id = ?`, seq, participantID)
	return err
}

func (s *Store) ListInbox(ctx context.Context, principal runtimemodel.Principal, after int64, limit int) ([]collmodel.Message, error) {
	inbox := s.mail(ctx, principal.ObjectiveID, after).
		FromUsernameNe(principal.Username).ToUsernameIn("", principal.Username)
	return listMail(principal.ObjectiveID, inbox.Limit(limit))
}

func (s *Store) ListMessages(ctx context.Context, objectiveID string, after int64, limit int) ([]collmodel.Message, error) {
	return listMail(objectiveID, s.mail(ctx, objectiveID, after).Limit(limit))
}

// mail selects an execution's mailbox after a cursor, oldest first.
func (s *Store) mail(ctx context.Context, objectiveID string, after int64) collmodel.MessageRowQuerySet {
	return collmodel.NewMessageRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).KindNe(collmodel.MessageChat).
		SeqGt(after).OrderAscBySeq()
}

func listMail(objectiveID string, query collmodel.MessageRowQuerySet) ([]collmodel.Message, error) {
	var rows []collmodel.MessageRow
	if err := query.All(&rows); err != nil {
		return nil, err
	}
	var messages []collmodel.Message
	for _, row := range rows {
		message, err := mailOf(objectiveID, row)
		if err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	return messages, nil
}
