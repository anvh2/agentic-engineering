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

const maxCompletionReasonBytes = 2000

const maxIssueTextBytes = 4 * 1024 * 32

type Store interface {
	WorkingIssues(context.Context) ([]workapi.Issue, error)
	WorkingIssue(context.Context, string) (workapi.Issue, error)
	SaveWorkingIssue(context.Context, workapi.Issue) error
	CompleteIssueManually(ctx context.Context, issueID string, revision int64, reason string) error
}

type Executions interface {
	WhileEditable(issueID string, edit func() error) error
	WhileIdle(issueID string, complete func() error) error
}

type Service struct {
	store      Store
	executions Executions
	log        logr.Logger
}

func New(storage Store, executions Executions, log logr.Logger) *Service {
	return &Service{store: storage, executions: executions, log: log}
}

func (s *Service) translate(operation string, err error) error {
	return store.TranslateAs(s.log.WithName("work"), operation, err, erp.IssueExecutionFailed)
}

func (s *Service) Board(ctx context.Context) ([]workapi.Issue, error) {
	issues, err := s.store.WorkingIssues(ctx)
	return issues, s.translate("list issues", err)
}

func (s *Service) Get(ctx context.Context, issueID string) (workapi.Issue, error) {
	issue, err := s.store.WorkingIssue(ctx, issueID)
	return issue, s.translate("get issue", err)
}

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
