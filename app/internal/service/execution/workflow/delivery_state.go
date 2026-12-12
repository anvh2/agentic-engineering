package workflow

import (
	"context"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

// queueDeliveries records that a Director message waits for each recipient's
// next turn. A message with no recipient has no delivery to track.
func (s *Service) queueDeliveries(ctx context.Context, seq int64, targets []participant) error {
	if len(targets) == 0 {
		return nil
	}
	queued := make([]collmodel.MessageDelivery, len(targets))
	for i, p := range targets {
		queued[i] = collmodel.MessageDelivery{
			MessageSeq: seq,
			Recipient:  p.profile.Username,
			Status:     collmodel.MessageDeliveryQueued,
		}
	}
	return s.durable.SaveMessageDeliveries(ctx, queued)
}

// settleDeliveries records the outcome of the turn that carried the messages
// to a participant. A failure to record it is logged and never fails the turn:
// the messages themselves stay queued in the checkpoint.
func (s *Service) settleDeliveries(ctx context.Context, p *participant, messages []pendingMessage, status, turnID, reason string) {
	logger := s.log.WithName("Service.settleDeliveries").WithValues("recipient", p.profile.Username)
	var settled []collmodel.MessageDelivery
	for _, m := range messages {
		if m.Seq == 0 {
			continue // checkpointed before deliveries were recorded
		}
		messageDelivery := collmodel.MessageDelivery{
			MessageSeq: m.Seq,
			Recipient:  p.profile.Username,
			Status:     status,
			TurnID:     turnID,
			Error:      reason,
		}
		settled = append(settled, messageDelivery)
	}
	if len(settled) == 0 {
		return
	}
	if err := s.durable.SaveMessageDeliveries(context.WithoutCancel(ctx), settled); err != nil {
		logger.Error(err, "Durable.SaveMessageDeliveries")
	}
}
