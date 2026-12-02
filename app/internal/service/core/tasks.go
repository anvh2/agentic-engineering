package core

import (
	"context"
	"errors"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Service) writeTask(ctx context.Context, tx store.Coordination, task *Task) error {
	task.UpdatedAt = s.now()
	err := tx.UpdateTask(ctx, *task)
	if errors.Is(err, store.ErrStale) {
		return conflict("task changed concurrently")
	}
	if err != nil {
		return err
	}
	task.Revision++
	return nil
}

// ClaimTask makes the caller the owner of an open task. Exactly one of any
// number of concurrent claimers with the same expected revision succeeds.
func (s *Service) ClaimTask(ctx context.Context, p Principal, taskID string, expectedRevision int64) (Task, error) {
	if p.Duty == DutyReviewer {
		return Task{}, erp.Forbidden // The reviewer must stay independent of the work.
	}
	var t Task
	err := s.tx(ctx, func(tx store.Coordination) error {
		if err := s.requireLiveTurn(ctx, tx, p); err != nil {
			return err
		}
		var err error
		if t, err = tx.FindTask(ctx, p.ObjectiveID, taskID); err != nil {
			return err
		}
		if t.Revision != expectedRevision {
			return conflict("revision is %d", t.Revision)
		}
		if t.Status != TaskOpen || !t.CanTransition(TaskInProgress) {
			return conflict("task is %s, owned by %q", t.Status, t.Owner)
		}
		t.Status, t.Owner = TaskInProgress, p.Username
		return s.writeTask(ctx, tx, &t)
	})
	return t, s.translate(ctx, "claim task", err)
}

// UpdateTask changes a task the caller owns. Setting TaskOpen releases it.
// Agents can never set accepted or rejected.
func (s *Service) UpdateTask(ctx context.Context, p Principal, in UpdateTaskInput) (Task, error) {
	in.Status = TaskStatus(strings.ToUpper(strings.TrimSpace(string(in.Status))))
	if in.Status != TaskOpen && in.Status != TaskInProgress && in.Status != TaskBlocked && in.Status != TaskSubmitted {
		if in.Status == TaskAccepted || in.Status == TaskRejected {
			return Task{}, erp.Forbidden
		}
		return Task{}, invalid("unknown status %q", in.Status)
	}
	if len(in.Summary) > MaxSummaryBytes {
		return Task{}, invalid("summary exceeds %d bytes", MaxSummaryBytes)
	}
	var t Task
	err := s.tx(ctx, func(tx store.Coordination) error {
		if err := s.requireLiveTurn(ctx, tx, p); err != nil {
			return err
		}
		var err error
		if t, err = tx.FindTask(ctx, p.ObjectiveID, in.TaskID); err != nil {
			return err
		}
		if t.Revision != in.ExpectedRevision {
			return conflict("revision is %d", t.Revision)
		}
		if t.Owner != p.Username {
			return conflict("task is owned by %q", t.Owner)
		}
		if !t.CanTransition(in.Status) {
			return conflict("task in %s cannot move to %s", t.Status, in.Status)
		}
		t.Status, t.Summary = in.Status, in.Summary
		if in.Status == TaskOpen {
			t.Owner = ""
		}
		return s.writeTask(ctx, tx, &t)
	})
	return t, s.translate(ctx, "update task", err)
}

// SetTaskVerdict is a trusted operation recording the result of independent
// verification and review of a submitted task.
func (s *Service) SetTaskVerdict(ctx context.Context, objectiveID, taskID string, expectedRevision int64, accepted bool, summary string, expectedReview ...string) (Task, error) {
	var t Task
	err := s.tx(ctx, func(tx store.Coordination) error {
		var err error
		if t, err = tx.FindTask(ctx, objectiveID, taskID); err != nil {
			return err
		}
		if t.Revision != expectedRevision {
			return conflict("revision is %d", t.Revision)
		}
		next := TaskRejected
		if accepted {
			next = TaskAccepted
		}
		if !t.CanTransition(next) {
			return conflict("only a submitted task can be judged; task is %s", t.Status)
		}
		if accepted {
			if err := requireReviewApproval(ctx, tx, objectiveID); err != nil {
				return err
			}
			if len(expectedReview) > 0 {
				reviews, err := tx.ListReviews(ctx, objectiveID)
				if err != nil {
					return err
				}
				if len(reviews) == 0 || reviews[len(reviews)-1].ID != expectedReview[0] {
					return conflict("the latest review changed")
				}
			}
		}
		t.Status, t.Summary = next, summary
		return s.writeTask(ctx, tx, &t)
	})
	return t, s.translate(ctx, "set task verdict", err)
}

// ListTasks is a trusted desktop read of an objective's tasks.
func (s *Service) ListTasks(ctx context.Context, objectiveID string) ([]Task, error) {
	tasks, err := s.store.ListTasks(ctx, objectiveID)
	return tasks, s.translate(ctx, "list tasks", err)
}
