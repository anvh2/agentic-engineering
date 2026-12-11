package core

import (
	"context"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// HandoffInput is one finished assignee turn. The runtime builds the text from
// the turn's final response; the agent makes no call for it.
type HandoffInput struct {
	ObjectiveID string
	TurnID      string
	Reviewer    string // participant handle
	Body        string // the message to the reviewer
	Summary     string // the task summary
}

// HandOff is a trusted operation: it submits the assignee's task and sends the
// reviewer the handoff message, atomically and once per turn. Repeating it for
// the same turn changes nothing. A task the assignee blocked or released is a
// conflict: it said that the work is not finished.
func (s *Service) HandOff(ctx context.Context, taskID string, in HandoffInput) (Task, error) {
	if err := validateBody(in.Body, MaxMessageBytes, "handoff"); err != nil {
		return Task{}, err
	}
	if err := validateBody(in.Summary, MaxSummaryBytes, "handoff summary"); err != nil {
		return Task{}, err
	}
	var (
		t       Task
		created bool
	)
	err := s.tx(ctx, func(tx store.Coordination) error {
		created = false // retries of the callback start over
		assignee, err := tx.FindAssignee(ctx, in.ObjectiveID)
		if errors.Is(err, store.ErrMissing) {
			return conflict("objective has no assignee")
		}
		if err != nil {
			return err
		}
		if t, err = tx.FindTask(ctx, in.ObjectiveID, taskID); err != nil {
			return err
		}
		key := "handoff-" + in.TurnID
		if _, _, err = tx.FindMessageReplay(ctx, in.ObjectiveID, assignee, key); err == nil {
			return nil
		}
		if !errors.Is(err, store.ErrMissing) {
			return err
		}
		if err := tx.RequireRecipient(ctx, in.ObjectiveID, in.Reviewer); err != nil {
			return err
		}
		if t.Owner != assignee || t.Status != TaskInProgress && t.Status != TaskSubmitted {
			return conflict("task is %s, owned by %q", t.Status, t.Owner)
		}
		t.Status, t.Summary = TaskSubmitted, in.Summary
		if err := s.writeTask(ctx, tx, &t); err != nil {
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
	return t, s.translate(ctx, "hand off", err)
}
