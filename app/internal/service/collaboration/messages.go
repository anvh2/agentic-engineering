package collaboration

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/ident"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// SendMessage stores a message from the caller to another participant, the
// human Director ("human") or everyone (""). Replaying the same idempotency
// key with the same recipient and body returns the original message.
func (s *Service) SendMessage(ctx context.Context, p runtimeapi.Principal, in collaborationapi.SendMessageInput) (collaborationapi.Message, error) {
	if err := validateBody(in.Body, collaborationapi.MaxMessageBytes, "message body"); err != nil {
		return collaborationapi.Message{}, err
	}
	if in.IdempotencyKey == "" || len(in.IdempotencyKey) > collaborationapi.MaxIdempotencyKeyBytes {
		return collaborationapi.Message{}, erp.Invalidf("idempotency_key is required and at most %d bytes", collaborationapi.MaxIdempotencyKeyBytes)
	}
	if strings.HasPrefix(in.IdempotencyKey, collmodel.HandoffKeyPrefix) {
		return collaborationapi.Message{}, erp.Invalidf("an idempotency_key may not start with %q", collmodel.HandoffKeyPrefix)
	}
	if in.To == p.Username {
		return collaborationapi.Message{}, erp.Invalidf("cannot send a message to yourself")
	}
	m, created, err := s.insertMessage(ctx, p.ObjectiveID, p.Username, &p, nil, in)
	if err == nil && created {
		s.notifyMessage(p.ObjectiveID)
	}
	return m, s.translate(ctx, "send message", err)
}

// PostHumanMessage is a trusted (desktop) operation: the Director writes into
// an objective's collaboration.
func (s *Service) PostHumanMessage(ctx context.Context, objectiveID, to, body, idempotencyKey string) (collaborationapi.Message, error) {
	return s.postHumanMessage(ctx, objectiveID, to, body, idempotencyKey, nil)
}

// PostIssueMessage is PostHumanMessage for a message that belongs to an issue
// conversation. The binding attributes it to the attempt it was written in, and
// the client request creates one message across every objective of the issue:
// a repeat, including one a fresh start replays into a new objective, returns
// the original message.
func (s *Service) PostIssueMessage(ctx context.Context, objectiveID, to, body, idempotencyKey string, binding store.MessageBinding) (collaborationapi.Message, error) {
	return s.postHumanMessage(ctx, objectiveID, to, body, idempotencyKey, &binding)
}

func (s *Service) postHumanMessage(ctx context.Context, objectiveID, to, body, idempotencyKey string, binding *store.MessageBinding) (collaborationapi.Message, error) {
	if err := validateBody(body, collaborationapi.MaxMessageBytes, "message body"); err != nil {
		return collaborationapi.Message{}, err
	}
	if idempotencyKey == "" {
		var err error
		idempotencyKey, err = ident.New("hum")
		if err != nil {
			return collaborationapi.Message{}, err
		}
	}
	m, created, err := s.insertMessage(ctx, objectiveID, runtimemodel.UsernameHuman, nil, binding, collaborationapi.SendMessageInput{To: to, Body: body, IdempotencyKey: idempotencyKey})
	if err == nil && created {
		s.notifyMessage(objectiveID)
	}
	return m, s.translate(ctx, "post human message", err)
}

func validateBody(v string, max int, what string) error {
	if strings.TrimSpace(v) == "" {
		return erp.Invalidf("%s is required", what)
	}
	if len(v) > max {
		return erp.Invalidf("%s exceeds %d bytes", what, max)
	}
	if !utf8.ValidString(v) {
		return erp.Invalidf("%s must be valid UTF-8", what)
	}
	return nil
}

func (s *Service) insertMessage(ctx context.Context, objectiveID, from string, author *runtimeapi.Principal, binding *store.MessageBinding, in collaborationapi.SendMessageInput) (collaborationapi.Message, bool, error) {
	digest := ident.SHA256(in.To + "\x00" + in.Body)
	var out collaborationapi.Message
	var created bool
	err := s.tx(ctx, func(tx store.Tx) error {
		if author != nil {
			if err := s.live.RequireLiveTurn(ctx, tx, *author); err != nil {
				return err
			}
		}
		if in.To != "" && in.To != runtimemodel.UsernameHuman {
			if err := tx.RequireRecipient(ctx, objectiveID, in.To); err != nil {
				return err
			}
		}
		if binding != nil {
			// The request is idempotent across the whole conversation. Only the
			// body must match: the recipients are resolved again for each objective.
			original, err := tx.FindIssueMessageReplay(ctx, binding.IssueUID, in.IdempotencyKey)
			if err == nil {
				if original.Body != in.Body {
					return erp.Conflictf("idempotency_key was already used with different content")
				}
				out = original
				return nil
			}
			if !errors.Is(err, store.ErrMissing) {
				return err
			}
		}
		existing, previousDigest, err := tx.FindMessageReplay(ctx, objectiveID, from, in.IdempotencyKey)
		if err == nil {
			if previousDigest != digest {
				return erp.Conflictf("idempotency_key was already used with different content")
			}
			out = existing
			return nil
		}
		if !errors.Is(err, store.ErrMissing) {
			return err
		}
		id, err := ident.New("msg")
		if err != nil {
			return err
		}
		out = collaborationapi.Message{
			ID:          id,
			ObjectiveID: objectiveID,
			From:        from,
			To:          in.To,
			Body:        in.Body,
			CreatedAt:   s.now(),
		}
		input := store.MessageInsert{
			Message: out,
			Digest:  digest,
			Key:     in.IdempotencyKey,
			Binding: binding,
		}
		if author != nil {
			input.TurnID = &author.TurnID
		}
		out.Seq, err = tx.InsertMessage(ctx, input)
		created = err == nil
		return err
	})
	return out, created, err
}

// ReadMessages returns messages addressed to the caller or to everyone, from
// others, in sequence order. It advances the caller's read cursor to the last
// returned message; this records that messages were fetched, not acted upon.
func (s *Service) ReadMessages(ctx context.Context, p runtimeapi.Principal, after int64, limit int) (collaborationapi.MessagePage, error) {
	if limit <= 0 {
		limit = collaborationapi.DefaultReadLimit
	}
	if limit > collaborationapi.MaxReadLimit {
		limit = collaborationapi.MaxReadLimit
	}
	if after < collaborationapi.AfterUnread {
		return collaborationapi.MessagePage{}, erp.Invalidf("after must be >= -1")
	}
	page := collaborationapi.MessagePage{Messages: []collaborationapi.Message{}}
	err := s.tx(ctx, func(tx store.Tx) error {
		if err := s.live.RequireLiveTurn(ctx, tx, p); err != nil {
			return err
		}
		if after == collaborationapi.AfterUnread {
			var err error
			after, err = tx.ReadCursor(ctx, p.ParticipantID)
			if err != nil {
				return err
			}
		}
		messages, err := tx.ListInbox(ctx, p, after, limit+1)
		if err != nil {
			return err
		}
		if len(messages) > limit {
			messages = messages[:limit]
			page.HasMore = true
		}
		// Bound the text returned to a native model. Remaining messages stay in
		// SQLite and are fetched with NextAfter; the cursor advances only through
		// the returned prefix. A single message is already capped at 16 KiB.
		bytes := 0
		for i, message := range messages {
			if bytes+len(message.Body) > collaborationapi.MaxReadPageBytes {
				messages = messages[:i]
				page.HasMore = true
				break
			}
			bytes += len(message.Body)
		}
		page.Messages = append(page.Messages, messages...)
		page.NextAfter = after
		if n := len(messages); n > 0 {
			page.NextAfter = messages[n-1].Seq
			return tx.AdvanceReadCursor(ctx, p.ParticipantID, page.NextAfter)
		}
		return nil
	})
	return page, s.translate(ctx, "read messages", err)
}

// ListMessages is a trusted (desktop) read of an objective's full
// collaboration log in sequence order.
func (s *Service) ListMessages(ctx context.Context, objectiveID string, after int64, limit int) ([]collaborationapi.Message, error) {
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	messages, err := s.store.ListMessages(ctx, objectiveID, after, limit)
	return messages, s.translate(ctx, "list messages", err)
}
