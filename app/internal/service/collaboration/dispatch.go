package collaboration

import (
	"context"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Service) UnreadMessages(ctx context.Context, participantID string, maxBytes int) (collaborationapi.MessagePage, error) {
	if maxBytes <= 0 || maxBytes > collaborationapi.MaxReadPageBytes {
		maxBytes = collaborationapi.MaxReadPageBytes
	}
	page := collaborationapi.MessagePage{Messages: []collaborationapi.Message{}}
	err := s.tx(ctx, func(tx store.Tx) error {
		page = collaborationapi.MessagePage{Messages: []collaborationapi.Message{}}
		p, err := tx.FindTurnParticipant(ctx, participantID)
		if err != nil {
			return err
		}
		after, err := tx.ReadCursor(ctx, participantID)
		if err != nil {
			return err
		}
		messages, err := tx.ListInbox(ctx, runtimeapi.Principal{
			ParticipantID: participantID,
			ObjectiveID:   p.ObjectiveID,
			Username:      p.Username,
		},
			after, collaborationapi.DefaultReadLimit+1)
		if err != nil {
			return err
		}
		if len(messages) > collaborationapi.DefaultReadLimit {
			messages, page.HasMore = messages[:collaborationapi.DefaultReadLimit], true
		}
		bytes := 0
		for i, message := range messages {
			if bytes+len(message.Body) > maxBytes {
				messages, page.HasMore = messages[:i], true
				break
			}
			bytes += len(message.Body)
		}
		page.Messages = append(page.Messages, messages...)
		page.NextAfter = after
		if n := len(messages); n > 0 {
			page.NextAfter = messages[n-1].Seq
		}
		return nil
	})
	return page, s.translate(ctx, "read unread messages", err)
}

func (s *Service) MarkFetched(ctx context.Context, participantID string, seq int64) error {
	if seq <= 0 {
		return nil
	}
	err := s.tx(ctx, func(tx store.Tx) error {
		return tx.AdvanceReadCursor(ctx, participantID, seq)
	})
	return s.translate(ctx, "mark messages fetched", err)
}
