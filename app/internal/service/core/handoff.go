package core

import (
	"context"
	"errors"

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// HandoffInput is one finished assignee turn. The runtime builds the text from
// the turn's final response; the agent makes no call for it.
type HandoffInput struct {
	ObjectiveID string
	TurnID      string
	Reviewer    string // participant handle
	Body        string // the message to the reviewer
}

// HandOff is a trusted operation: it sends the reviewer the message that hands
// the assignee's turn over, once per turn. Repeating it for the same turn
// changes nothing. The message is what lets the reviewer submit a review.
func (s *Service) HandOff(ctx context.Context, in HandoffInput) error {
	if err := validateBody(in.Body, MaxMessageBytes, "handoff"); err != nil {
		return err
	}
	var created bool
	err := s.tx(ctx, func(tx store.Coordination) error {
		created = false // retries of the callback start over
		assignee, err := tx.FindAssignee(ctx, in.ObjectiveID)
		if errors.Is(err, store.ErrMissing) {
			return conflict("objective has no assignee")
		}
		if err != nil {
			return err
		}
		key := coordination.HandoffKeyPrefix + in.TurnID
		if _, _, err = tx.FindMessageReplay(ctx, in.ObjectiveID, assignee, key); err == nil {
			return nil
		}
		if !errors.Is(err, store.ErrMissing) {
			return err
		}
		if err := tx.RequireRecipient(ctx, in.ObjectiveID, in.Reviewer); err != nil {
			return err
		}
		id, err := newID("msg")
		if err != nil {
			return err
		}
		_, err = tx.InsertMessage(ctx, coordination.MessageInsert{
			Message: Message{
				ID:          id,
				ObjectiveID: in.ObjectiveID,
				From:        assignee,
				To:          in.Reviewer,
				Body:        in.Body,
				CreatedAt:   s.now(),
			},
			TurnID: &in.TurnID,
			Digest: sha256Hex(in.Reviewer + "\x00" + in.Body),
			Key:    key,
		})
		created = err == nil
		return err
	})
	if err == nil && created {
		s.notifyMessage(in.ObjectiveID)
	}
	return s.translate(ctx, "hand off", err)
}

// AcceptObjective is the trusted record of the Director's acceptance. In one
// transaction it requires that approved is the objective's latest review and an
// approval, closes the sessions of the generation and records the acceptance.
// The recorded acceptance is what recovery reads when the application stopped
// during an acceptance. While a turn of the objective runs it is refused,
// because an agent is still working. Accepting an objective already DONE
// changes nothing.
func (s *Service) AcceptObjective(ctx context.Context, objectiveID, approved string) error {
	err := s.tx(ctx, func(tx store.Coordination) error {
		view, err := tx.FindObjective(ctx, objectiveID)
		if err != nil {
			return err
		}
		if view.Status == ObjectiveDone {
			return nil
		}
		if err := requireReviewApproval(ctx, tx, objectiveID); err != nil {
			return err
		}
		reviews, err := tx.ListReviews(ctx, objectiveID)
		if err != nil {
			return err
		}
		if len(reviews) == 0 || reviews[len(reviews)-1].ID != approved {
			return conflict("the latest review changed")
		}
		if err := tx.SettleObjective(ctx, objectiveID, s.now()); err != nil {
			return err
		}
		return tx.MarkObjectiveAccepted(ctx, objectiveID, s.now())
	})
	return s.translate(ctx, "accept objective", err)
}

// ObjectiveStatus returns ACTIVE, DONE or CANCELLED.
func (s *Service) ObjectiveStatus(ctx context.Context, objectiveID string) (string, error) {
	view, err := s.store.FindObjective(ctx, objectiveID)
	return view.Status, s.translate(ctx, "read objective", err)
}
