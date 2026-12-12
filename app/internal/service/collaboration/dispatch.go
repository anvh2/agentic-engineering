package collaboration

import (
	"context"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// Trusted operations the issue runtime performs before it dispatches a turn,
// so an agent does not spend model round-trips learning or doing what the
// runtime already holds (M1 round-trip reduction). Each one does what the
// equivalent agent tool does, with the same checks and transitions, and leaves
// the same durable record. None of them judges the work.

// UnreadMessages returns the participant's messages after its read cursor, in
// sequence order, as read_messages without after would: from others, to the
// participant or to everyone, at most DefaultReadLimit messages and maxBytes of
// bodies (at most MaxReadPageBytes). It does not move the cursor; the caller
// marks the messages fetched with MarkFetched once they reached the agent.
func (s *Service) UnreadMessages(ctx context.Context, participantID string, maxBytes int) (collaborationapi.MessagePage, error) {
	if maxBytes <= 0 || maxBytes > collaborationapi.MaxReadPageBytes {
		maxBytes = collaborationapi.MaxReadPageBytes
	}
	page := collaborationapi.MessagePage{Messages: []collmodel.Message{}}
	err := s.tx(ctx, func(tx store.Tx) error {
		page = collaborationapi.MessagePage{Messages: []collmodel.Message{}} // retries of the callback start over
		p, err := tx.FindTurnParticipant(ctx, participantID)
		if err != nil {
			return err
		}
		after, err := tx.ReadCursor(ctx, participantID)
		if err != nil {
			return err
		}
		messages, err := tx.ListInbox(ctx, runtimemodel.Principal{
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

// MarkFetched advances the participant's read cursor through seq, as the
// read_messages call that returned those messages would have. The cursor never
// moves back, so a read the agent made itself in the meantime is kept.
func (s *Service) MarkFetched(ctx context.Context, participantID string, seq int64) error {
	if seq <= 0 {
		return nil
	}
	err := s.tx(ctx, func(tx store.Tx) error {
		return tx.AdvanceReadCursor(ctx, participantID, seq)
	})
	return s.translate(ctx, "mark messages fetched", err)
}
