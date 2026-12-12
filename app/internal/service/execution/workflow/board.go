package workflow

import (
	"context"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// BoardStore is the part of the board the workflow reads; the project and work
// modules own every change to projects and issues except the comments an
// execution appends.
type BoardStore interface {
	WorkingProject(context.Context, string) (projectmodel.Project, error)
	WorkingIssue(context.Context, string) (workmodel.Issue, error)
	AppendIssueComment(context.Context, string, workmodel.Comment) (workmodel.Comment, error)
}

// WhileEditable runs edit when no execution of the issue is running or waiting
// for the Director. It holds the workflow's lock, so an execution cannot start
// between the check and the write. The work module calls it.
func (s *Service) WhileEditable(issueID string, edit func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.executions[issueID]; e != nil && (e.running || e.view.Phase == workflowapi.PhaseInReview) {
		return erp.IssueRunning
	}
	return edit()
}

// WhileIdle runs complete when nothing works on the issue, then tells the
// workflow's observers the issue changed. The work module calls it for the
// Director's manual completion: a running turn or acceptance must have stopped,
// and a workspace lease still held belongs to a process that survived, as after
// an interrupted run.
func (s *Service) WhileIdle(issueID string, complete func() error) error {
	if err := s.readable(issueID); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return erp.IssueRunning
	}
	if e := s.executions[issueID]; e != nil {
		if e.running {
			return erp.IssueCompletionNotAllowed
		}
		if err := verifyIdle(e); err != nil {
			s.log.Error(err, "manual completion refused", "issue_id", issueID)
			return err
		}
	}
	if err := complete(); err != nil {
		return err
	}
	s.notify(issueID)
	return nil
}

func (s *Service) boardError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrMissing) {
		return erp.NotFound
	}
	if errors.Is(err, store.ErrStale) {
		return erp.Conflict
	}
	s.log.Error(err, "persist or read Working issue")
	return erp.IssueExecutionFailed
}
