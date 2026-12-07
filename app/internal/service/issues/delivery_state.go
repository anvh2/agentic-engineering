package issues

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// queueDeliveries records that a Director message waits for each recipient's
// next turn. A message with no recipient has no delivery to track.
func (s *Service) queueDeliveries(ctx context.Context, seq int64, targets []participant) error {
	if len(targets) == 0 {
		return nil
	}
	queued := make([]store.MessageDelivery, len(targets))
	for i, p := range targets {
		queued[i] = store.MessageDelivery{MessageSeq: seq, Recipient: p.profile.Username, Status: store.MessageDeliveryQueued}
	}
	return s.durable.SaveMessageDeliveries(ctx, queued)
}

// settleDeliveries records the outcome of the turn that carried the messages
// to a participant. A failure to record it is logged and never fails the turn:
// the messages themselves stay queued in the checkpoint.
func (s *Service) settleDeliveries(ctx context.Context, p *participant, messages []pendingMessage, status, turnID, reason string) {
	logger := s.log.WithName("Service.settleDeliveries").WithValues("recipient", p.profile.Username)
	var settled []store.MessageDelivery
	for _, m := range messages {
		if m.Seq == 0 {
			continue // checkpointed before deliveries were recorded
		}
		settled = append(settled, store.MessageDelivery{MessageSeq: m.Seq, Recipient: p.profile.Username, Status: status, TurnID: turnID, Error: reason})
	}
	if len(settled) == 0 {
		return
	}
	if err := s.durable.SaveMessageDeliveries(context.WithoutCancel(ctx), settled); err != nil {
		logger.Error(err, "Durable.SaveMessageDeliveries")
	}
}
