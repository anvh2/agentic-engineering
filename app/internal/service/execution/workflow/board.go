package workflow

import (
	"context"
	"errors"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type BoardStore interface {
	WorkingProject(context.Context, string) (projectapi.Project, error)
	WorkingIssue(context.Context, string) (workapi.Issue, error)
	AppendIssueComment(context.Context, string, workapi.Comment) (workapi.Comment, error)
}

func (s *Service) WhileEditable(issueID string, edit func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.executions[issueID]; e != nil && (e.running || e.view.Phase == workflowapi.PhaseInReview) {
		return erp.IssueRunning
	}
	return edit()
}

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
