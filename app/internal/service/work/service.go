// Package work owns the issues of the Director's board: their requirements,
// priority, assignment and status. An issue is the source of truth for what
// the agents must build; executing it belongs to the execution workflow.
package work

import (
	"context"
	"regexp"
	"strings"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	"github.com/go-logr/logr"
	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	model "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var issuePrefix = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,7}$`)

// maxCompletionReasonBytes bounds the reason kept in the activity history.
const maxCompletionReasonBytes = 2000

// maxIssueTextBytes bounds an issue's title and description together.
const maxIssueTextBytes = 4 * 1024 * 32

// Store is the part of the persistent store the work module uses.
type Store interface {
	WorkingIssues(context.Context) ([]workapi.Issue, error)
	WorkingIssue(context.Context, string) (workapi.Issue, error)
	SaveWorkingIssue(context.Context, workapi.Issue) error
	CompleteIssueManually(ctx context.Context, issueID string, revision int64, reason string) error
}

// Executions is how the board asks the execution workflow whether an issue may
// change. The workflow runs the change while it holds its own lock, so an
// execution cannot start between the check and the write.
type Executions interface {
	// WhileEditable runs edit when no execution of the issue is running or
	// waiting for the Director, and returns erp.IssueRunning otherwise.
	WhileEditable(issueID string, edit func() error) error
	// WhileIdle runs complete when nothing works on the issue, then tells the
	// workflow the issue changed.
	WhileIdle(issueID string, complete func() error) error
}

// Service reads and changes the issues of the board.
type Service struct {
	store      Store
	executions Executions
	log        logr.Logger
}

// New returns a work service over store.
func New(storage Store, executions Executions, log logr.Logger) *Service {
	return &Service{store: storage, executions: executions, log: log}
}

func (s *Service) translate(operation string, err error) error {
	return store.TranslateAs(s.log.WithName("work"), operation, err, erp.IssueExecutionFailed)
}

// Board lists every issue with its comments and completions.
func (s *Service) Board(ctx context.Context) ([]workapi.Issue, error) {
	issues, err := s.store.WorkingIssues(ctx)
	return issues, s.translate("list issues", err)
}

// Get returns one issue.
func (s *Service) Get(ctx context.Context, issueID string) (workapi.Issue, error) {
	issue, err := s.store.WorkingIssue(ctx, issueID)
	return issue, s.translate("get issue", err)
}

// Save validates and stores an issue, creating it when its revision is zero.
// Comments and completions are never written here: they have their own paths.
func (s *Service) Save(ctx context.Context, issue workapi.Issue) (workapi.Issue, error) {
	issue.Title = strings.TrimSpace(issue.Title)
	if issue.Title == "" {
		return workapi.Issue{}, erp.Invalid(erp.IssueTitleRequired)
	}
	if issue.ID == "" || issue.Project == "" || !issue.Status.Valid() || !issue.Priority.Valid() || !issue.WorkspacePolicy.Allows(issue.CommitPolicy) {
		return workapi.Issue{}, erp.IssueInvalid
	}
	if issue.Revision == 0 {
		if _, err := uuid.Parse(issue.ID); err != nil || !issuePrefix.MatchString(issue.IssueKey) || (issue.Status != model.Backlog && issue.Status != model.Todo) {
			return workapi.Issue{}, erp.IssueInvalid
		}
	}
	if len(issue.Title)+len(issue.Description) > maxIssueTextBytes {
		return workapi.Issue{}, erp.Invalid(erp.IssueTextTooLong)
	}
	// Review must be independent (D-06). Start refuses the same agent too, for
	// records saved before this check or imported.
	if issue.Assignee != "" && issue.Assignee == issue.Reviewer {
		return workapi.Issue{}, erp.IssueAssignmentRequired
	}
	issue.Comments, issue.Completions = nil, nil
	err := s.executions.WhileEditable(issue.ID, func() error {
		return s.store.SaveWorkingIssue(ctx, issue)
	})
	if err != nil {
		return workapi.Issue{}, s.translate("save issue", err)
	}
	return s.Get(ctx, issue.ID)
}

// CompleteManually is the Director's explicit override that moves an issue to
// Done from any other status, whatever its execution, review or delivery
// reached; the reason is optional. It is not an acceptance: the execution, its
// reviews, delivery, telemetry and usage are left as recorded, and nothing is
// accepted, delivered or merged. A running turn or acceptance must be stopped,
// and have stopped, first. Only the desktop calls it; agents have no tool for it.
func (s *Service) CompleteManually(ctx context.Context, issueID, reason string, revision int64) (workapi.Issue, error) {
	reason = strings.TrimSpace(reason)
	if len(reason) > maxCompletionReasonBytes {
		return workapi.Issue{}, erp.IssueCompletionReason
	}
	err := s.executions.WhileIdle(issueID, func() error {
		return s.store.CompleteIssueManually(ctx, issueID, revision, reason)
	})
	if err != nil {
		return workapi.Issue{}, s.translate("complete issue", err)
	}
	return s.Get(ctx, issueID)
}
