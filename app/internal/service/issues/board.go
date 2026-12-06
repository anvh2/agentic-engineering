package issues

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/models/delivery"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var issuePrefix = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,7}$`)

type BoardStore interface {
	WorkingProject(context.Context, string) (working.Project, error)
	WorkingProjects(context.Context) ([]working.Project, error)
	SaveWorkingProjects(context.Context, []working.Project, bool) error
	WorkingIssues(context.Context) ([]working.Issue, error)
	WorkingIssue(context.Context, string) (working.Issue, error)
	ImportWorkingIssues(context.Context, []working.Issue) error
	SaveWorkingIssue(context.Context, working.Issue) error
	AppendIssueComment(context.Context, string, working.Comment) (working.Comment, error)
}

func (s *Service) Board(ctx context.Context) ([]working.Issue, error) {
	result, err := s.board.WorkingIssues(ctx)
	return result, s.boardError(err)
}

func (s *Service) ImportBoard(ctx context.Context, records []working.Issue) ([]working.Issue, error) {
	for i := range records {
		record := &records[i]
		record.Revision = 0
		if record.WorkspacePolicy == "" {
			record.WorkspacePolicy = working.Isolated
		}
		if record.CommitPolicy == "" {
			record.CommitPolicy = working.AllowCommits
		}
		if record.ID == "" || len(record.ID) > 128 || !record.Status.Valid() || !record.Priority.Valid() || !record.WorkspacePolicy.Allows(record.CommitPolicy) {
			return nil, ErrInvalidRequest
		}
	}
	if len(records) > 0 {
		if err := s.board.ImportWorkingIssues(ctx, records); err != nil {
			return nil, s.boardError(err)
		}
	}
	return s.Board(ctx)
}

func (s *Service) SaveIssue(ctx context.Context, issue working.Issue) (working.Issue, error) {
	issue.Title = strings.TrimSpace(issue.Title)
	if issue.ID == "" || issue.Project == "" || issue.Title == "" || !issue.Status.Valid() || !issue.Priority.Valid() || !issue.WorkspacePolicy.Allows(issue.CommitPolicy) {
		return working.Issue{}, ErrInvalidRequest
	}
	if issue.Revision == 0 {
		if _, err := uuid.Parse(issue.ID); err != nil || !issuePrefix.MatchString(issue.IssueKey) || (issue.Status != working.Backlog && issue.Status != working.Todo) {
			return working.Issue{}, ErrInvalidRequest
		}
	}
	if len(issue.Title)+len(issue.Description)+len(issue.Criteria) > 4*1024*32 {
		return working.Issue{}, ErrInvalidRequest
	}
	// Review must be independent (D-06). Start refuses the same agent too, for
	// records saved before this check or imported.
	if issue.Assignee != "" && issue.Assignee == issue.Reviewer {
		return working.Issue{}, erp.IssueAssignmentRequired
	}
	issue.Comments = nil
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.executions[issue.ID]; e != nil && (e.running || e.view.Phase == PhaseInReview) {
		return working.Issue{}, ErrAlreadyRunning
	}
	if err := s.board.SaveWorkingIssue(ctx, issue); err != nil {
		return working.Issue{}, s.boardError(err)
	}
	rec, err := s.board.WorkingIssue(ctx, issue.ID)
	return rec, s.boardError(err)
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
	return ErrExecutionFailed
}

func (s *Service) Projects(ctx context.Context, projects []working.Project, importing bool) ([]working.Project, error) {
	for _, p := range projects {
		if p.ID == "" || strings.TrimSpace(p.Name) == "" || len(p.Repositories) > maxRepositories {
			return nil, ErrInvalidRequest
		}
		linked := make([]string, 0, len(p.Repositories))
		for _, r := range p.Repositories {
			if r.ID == "" || strings.TrimSpace(r.Path) == "" {
				return nil, ErrInvalidRequest
			}
			linked = append(linked, r.ID)
		}
		// A one-time import keeps what the desktop held; delivery refuses an
		// invalid declaration later with the same reason.
		if importing {
			continue
		}
		if err := delivery.ValidateDependencies(p.DeliveryDependencies, linked); err != nil {
			return nil, fmt.Errorf("%w: project %q: %s", erp.DeliveryInvalid, p.Name, strings.TrimPrefix(err.Error(), delivery.ErrInvalidPlan.Error()+": "))
		}
	}
	if len(projects) > 0 {
		if err := s.board.SaveWorkingProjects(ctx, projects, importing); err != nil {
			return nil, s.boardError(err)
		}
	}
	current, err := s.board.WorkingProjects(ctx)
	return current, s.boardError(err)
}
