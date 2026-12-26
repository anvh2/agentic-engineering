package document

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// dispatchTimeout bounds one look at a plan.
const dispatchTimeout = 30 * time.Second

// startNamespace derives the idempotency key of an orchestrated start, so a
// repeated look at a plan (a duplicated notification, a restart) replays
// the same start instead of launching a second execution.
var startNamespace = uuid.MustParse("6f2d4c1e-8b0a-4f39-9a57-2b6c3e1d7a40")

// StartKey is the workflow idempotency key of the orchestrated start of an
// issue of the plan with UID plan.
func StartKey(plan string, issueID int64) string {
	return uuid.NewSHA1(startNamespace, fmt.Appendf(nil, "plan:%s:issue:%d", plan, issueID)).String()
}

func (s *service) IssueChanged(issueID int64) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), dispatchTimeout)
		defer cancel()
		plan, _, found, err := s.cfg.Store.IssuePlan(ctx, issueID)
		if err != nil {
			s.log.Error(err, "Store.IssuePlan", "issue_id", issueID)
			return
		}
		// A paused plan is looked at too: its notes are still written.
		if found && (plan.Orchestration == models.OrchestrationRunning || plan.Orchestration == models.OrchestrationPaused) {
			s.enqueue(plan.ID)
		}
	}()
}

func (s *service) enqueue(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.pending[id] = struct{}{}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// work looks at one plan at a time, so two notifications never start the
// same issue twice in parallel. It sleeps while nothing is pending.
func (s *service) work() {
	defer s.stopped.Done()
	for {
		select {
		case <-s.done:
			return
		case <-s.wake:
		}
		for {
			s.mu.Lock()
			var id int64
			for pending := range s.pending {
				id = pending
				break
			}
			delete(s.pending, id)
			s.mu.Unlock()
			if id == 0 {
				break
			}
			s.dispatch(id)
		}
	}
}

func (s *service) reconcile() {
	ctx, cancel := context.WithTimeout(context.Background(), dispatchTimeout)
	defer cancel()
	plans, err := s.cfg.Store.RunningPlans(ctx)
	if err != nil {
		s.log.Error(err, "Store.RunningPlans")
		return
	}
	for _, plan := range plans {
		s.enqueue(plan.ID)
	}
}

// dispatch starts the issues of a running plan that are ready: in To Do,
// with an assignee and a different reviewer, never started, and with every
// dependency done. An issue that has an execution, stopped or finished, is
// the Lead's or the Owner's to continue; it is never restarted here.
func (s *service) dispatch(id int64) {
	executions := s.executions()
	if executions == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), dispatchTimeout)
	defer cancel()
	s.dispatching.Lock()
	defer s.dispatching.Unlock()
	logger := s.log.WithValues("document_id", id)
	plan, err := s.cfg.Store.Document(ctx, id, 0)
	if err != nil {
		logger.Error(err, "Store.Document")
		return
	}
	if plan.ApprovedRevision == 0 || plan.Orchestration != models.OrchestrationRunning && plan.Orchestration != models.OrchestrationPaused {
		return
	}
	links, err := s.cfg.Store.PlanIssueLinks(ctx, id)
	if err != nil {
		logger.Error(err, "Store.PlanIssueLinks")
		return
	}
	s.observe(ctx, plan.Document, links, executions)
	if plan.Orchestration != models.OrchestrationRunning {
		return
	}
	for _, link := range links {
		issue, err := s.cfg.Store.Issue(ctx, link.TargetID)
		if err != nil {
			continue
		}
		if issue.Status != models.IssueStatusTodo || issue.AssigneeID == nil || issue.ReviewerID == nil || *issue.AssigneeID == *issue.ReviewerID {
			continue
		}
		if waiting, err := s.waitingFor(ctx, link); err != nil || len(waiting) > 0 {
			continue
		}
		current, err := executions.Get(ctx, issue.ID)
		if err != nil || current.ID != 0 {
			continue
		}
		started, err := executions.Start(models.WithActor(ctx, models.ActorRuntime), executionapi.StartRequest{IssueID: issue.ID, Key: StartKey(plan.UID, issue.ID)})
		if err != nil {
			logger.Error(err, "Executions.Start", "issue_id", issue.ID)
			continue
		}
		logger.Info("started a ready plan issue", "issue", issue.Key, "execution_id", started.ID)
	}
}

// Close stops the orchestration worker. Executions it started keep running
// under the workflow.
func (s *service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	close(s.done)
	s.mu.Unlock()
	s.stopped.Wait()
}
