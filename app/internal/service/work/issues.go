package work

import (
	"context"
	"errors"
	"slices"
	"strings"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	api "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var (
	statuses   = []models.IssueStatus{models.IssueStatusBacklog, models.IssueStatusTodo, models.IssueStatusInProgress, models.IssueStatusInReview, models.IssueStatusDone}
	priorities = []models.IssuePriority{models.IssuePriorityUrgent, models.IssuePriorityHigh, models.IssuePriorityMedium, models.IssuePriorityLow, models.IssuePriorityLowest, models.IssuePriorityNoPriority}
)

func (s *service) Save(ctx context.Context, issue models.Issue) (api.Issue, error) {
	logger := s.log.WithName("Work.Save")
	issue.Title = strings.TrimSpace(issue.Title)
	issue.Scope = normalScope(issue.Scope)
	if err := validate(issue); err != nil {
		return api.Issue{}, err
	}
	id := issue.ID
	var err error
	if id == 0 {
		id, err = s.store.CreateIssue(ctx, issue)
	} else {
		err = s.executions.WhileEditable(id, func() error { return s.store.UpdateIssue(ctx, issue) })
	}
	var public erp.Code
	if errors.As(err, &public) {
		return api.Issue{}, err
	}
	if errors.Is(err, store.ErrMissing) {
		return api.Issue{}, erp.NotFound
	}
	if errors.Is(err, store.ErrStale) {
		return api.Issue{}, erp.Conflict
	}
	if errors.Is(err, store.ErrScopeRepository) {
		return api.Issue{}, erp.Invalid(erp.IssueScopeInvalid)
	}
	if err != nil {
		logger.Error(err, "Store.SaveIssue")
		return api.Issue{}, erp.IssueExecutionFailed
	}
	saved, err := s.store.Issue(ctx, id)
	if err != nil {
		logger.Error(err, "Store.Issue")
		return api.Issue{}, erp.IssueExecutionFailed
	}
	return saved, nil
}

func (s *service) CompleteManually(ctx context.Context, id, version int64, reason string) (api.Issue, error) {
	logger := s.log.WithName("Work.CompleteManually")
	reason = strings.TrimSpace(reason)
	if len(reason) > api.MaxCompletionReasonBytes {
		return api.Issue{}, erp.IssueCompletionReason
	}
	err := s.executions.WhileIdle(id, func() error { return s.store.CompleteIssueManually(ctx, id, version, reason) })
	var public erp.Code
	if errors.As(err, &public) {
		return api.Issue{}, err
	}
	if errors.Is(err, store.ErrMissing) {
		return api.Issue{}, erp.NotFound
	}
	if errors.Is(err, store.ErrStale) {
		return api.Issue{}, erp.Conflict
	}
	if err != nil {
		logger.Error(err, "Store.CompleteIssueManually")
		return api.Issue{}, erp.IssueExecutionFailed
	}
	completed, err := s.store.Issue(ctx, id)
	if err != nil {
		logger.Error(err, "Store.Issue")
		return api.Issue{}, erp.IssueExecutionFailed
	}
	return completed, nil
}

func validate(issue models.Issue) error {
	if issue.Title == "" {
		return erp.Invalid(erp.IssueTitleRequired)
	}
	if issue.ProjectID == 0 || !slices.Contains(statuses, issue.Status) || !slices.Contains(priorities, issue.Priority) || !allows(issue.WorkspacePolicy, issue.CommitPolicy) {
		return erp.IssueInvalid
	}
	if issue.ID == 0 && issue.Status != models.IssueStatusBacklog && issue.Status != models.IssueStatusTodo {
		return erp.IssueInvalid
	}
	if len(issue.Title)+len(issue.Description) > api.MaxIssueTextBytes {
		return erp.Invalid(erp.IssueTextTooLong)
	}
	if issue.AssigneeID != nil && issue.ReviewerID != nil && *issue.AssigneeID == *issue.ReviewerID {
		return erp.IssueAssignmentRequired
	}
	return validScope(issue)
}

// normalScope sorts and de-duplicates an issue's repository scope and trims
// its base branch, so equal scopes compare equal on retry.
func normalScope(scope models.IssueScope) models.IssueScope {
	ids := slices.Compact(slices.Sorted(slices.Values(scope.RepositoryIDs)))
	if len(ids) == 0 {
		ids = nil
	}
	return models.IssueScope{RepositoryIDs: ids, BaseBranch: strings.TrimSpace(scope.BaseBranch), Context: scope.Context}
}

func validScope(issue models.Issue) error {
	scope := issue.Scope
	if len(scope.RepositoryIDs) > projectapi.MaxRepositories || slices.ContainsFunc(scope.RepositoryIDs, func(id int64) bool { return id <= 0 }) {
		return erp.Invalid(erp.IssueScopeInvalid)
	}
	if scope.BaseBranch == "" {
		return nil
	}
	if issue.WorkspacePolicy != models.WorkspacePolicyIsolated || !workspace.ValidBranch(scope.BaseBranch) {
		return erp.Invalid(erp.IssueScopeInvalid)
	}
	return nil
}

func allows(workspace models.WorkspacePolicy, commit models.CommitPolicy) bool {
	return workspace == models.WorkspacePolicyIsolated && (commit == models.CommitPolicyNoCommits || commit == models.CommitPolicyAllowCommits) ||
		workspace == models.WorkspacePolicyCurrent && commit == models.CommitPolicyNoCommits
}
