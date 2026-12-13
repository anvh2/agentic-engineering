package collaboration

import (
	"context"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/ident"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// HandOff is a trusted operation: it sends the reviewer the message that hands
// the assignee's turn over, once per turn. Repeating it for the same turn
// changes nothing. The message is what lets the reviewer submit a review.
func (s *Service) HandOff(ctx context.Context, in collaborationapi.HandoffInput) error {
	if err := validateBody(in.Body, collaborationapi.MaxMessageBytes, "handoff"); err != nil {
		return err
	}
	var created bool
	err := s.tx(ctx, func(tx store.Tx) error {
		created = false // retries of the callback start over
		assignee, err := tx.FindAssignee(ctx, in.ObjectiveID)
		if errors.Is(err, store.ErrMissing) {
			return erp.Conflictf("objective has no assignee")
		}
		if err != nil {
			return err
		}
		key := collmodel.HandoffKeyPrefix + in.TurnID
		if _, _, err = tx.FindMessageReplay(ctx, in.ObjectiveID, assignee, key); err == nil {
			return nil
		}
		if !errors.Is(err, store.ErrMissing) {
			return err
		}
		if err := tx.RequireRecipient(ctx, in.ObjectiveID, in.Reviewer); err != nil {
			return err
		}
		id, err := ident.New("msg")
		if err != nil {
			return err
		}
		_, err = tx.InsertMessage(ctx, store.MessageInsert{
			Message: collaborationapi.Message{
				ID:          id,
				ObjectiveID: in.ObjectiveID,
				From:        assignee,
				To:          in.Reviewer,
				Body:        in.Body,
				CreatedAt:   s.now(),
			},
			TurnID: &in.TurnID,
			Digest: ident.SHA256(in.Reviewer + "\x00" + in.Body),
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
