package workflow

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *service) Start(ctx context.Context, req executionapi.StartRequest) (executionapi.Execution, error) {
	logger := s.log.WithName("Workflow.Start").WithValues("issue_id", req.IssueID)
	if len(req.Key) > maxRequestKeyBytes {
		return executionapi.Execution{}, fmt.Errorf("%w: request key is too long", erp.IssueInvalid)
	}
	if req.Fresh && req.Continue {
		return executionapi.Execution{}, fmt.Errorf("%w: a start is either fresh or a continuation", erp.IssueInvalid)
	}
	s.mu.Lock()
	replayed, err := s.replayLocked(ctx, req)
	if err != nil || replayed != nil {
		defer s.mu.Unlock()
		if err != nil {
			return executionapi.Execution{}, err
		}
		return s.view(ctx, replayed)
	}
	s.mu.Unlock()
	issue, err := s.store.Issue(ctx, req.IssueID)
	if errors.Is(err, store.ErrMissing) {
		return executionapi.Execution{}, erp.IssueNotFound
	}
	if err != nil {
		logger.Error(err, "Store.Issue")
		return executionapi.Execution{}, erp.IssueExecutionFailed
	}
	if issue.Status != models.IssueStatusTodo && issue.Status != models.IssueStatusInProgress {
		return executionapi.Execution{}, erp.IssueInvalid
	}
	assignee, reviewer, err := s.assignment(ctx, issue)
	if err != nil {
		return executionapi.Execution{}, err
	}
	project, err := s.store.Project(ctx, issue.ProjectID)
	if err != nil {
		logger.Error(err, "Store.Project", "project_id", issue.ProjectID)
		return executionapi.Execution{}, erp.IssueExecutionFailed
	}
	linked, err := scoped(project.Repositories, issue.Scope)
	if err != nil {
		return executionapi.Execution{}, err
	}
	repositories, err := s.resolveRepositories(ctx, linked)
	if err != nil {
		return executionapi.Execution{}, err
	}

	issue.Scope = s.startContext(ctx, issue.ProjectID, issue.Scope)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return executionapi.Execution{}, errors.New("application is shutting down")
	}
	if replayed, err := s.replayLocked(ctx, req); err != nil || replayed != nil {
		if err != nil {
			return executionapi.Execution{}, err
		}
		return s.view(ctx, replayed)
	}
	previous, err := s.executionLocked(ctx, req.IssueID)
	if err != nil {
		return executionapi.Execution{}, erp.IssueExecutionFailed
	}
	if previous != nil && previous.running {
		return executionapi.Execution{}, erp.IssueRunning
	}
	if previous != nil && previous.row.Phase == models.ExecutionPhaseInReview {
		return executionapi.Execution{}, erp.IssueAwaitingDirector
	}
	fresh := req.Fresh || previous == nil || previous.row.Phase == models.ExecutionPhaseAccepted || previous.row.Phase == models.ExecutionPhaseCancelled
	var e *execution
	if req.Continue {
		e, err = s.continueLocked(ctx, previous, req, issue, project, assignee, reviewer, repositories)
	} else if fresh {
		e, err = s.freshLocked(ctx, previous, req, issue, project, assignee, reviewer, repositories)
	} else {
		e, err = s.retryLocked(ctx, previous, req, issue, project, assignee, reviewer, repositories)
	}
	if err != nil {
		return executionapi.Execution{}, err
	}
	s.executions[req.IssueID] = e
	s.startWorkerLocked(e)
	return s.view(ctx, e)
}

func (s *service) replayLocked(ctx context.Context, req executionapi.StartRequest) (*execution, error) {
	logger := s.log.WithName("Workflow.replay").WithValues("issue_id", req.IssueID)
	if req.Key == "" {
		return nil, nil
	}
	attempt, err := s.store.AttemptByKey(ctx, req.Key)
	if errors.Is(err, store.ErrMissing) {
		return nil, nil
	}
	if err != nil {
		logger.Error(err, "Store.AttemptByKey")
		return nil, erp.IssueExecutionFailed
	}
	row, err := s.store.Execution(ctx, attempt.ExecutionID)
	if err != nil {
		logger.Error(err, "Store.Execution", "execution_id", attempt.ExecutionID)
		return nil, erp.IssueExecutionFailed
	}
	first := attempt.Number > 1 && attempt.Number == row.Metadata.FirstAttemptNumber
	continued := first && row.Metadata.ContinuedFrom != 0
	if row.IssueID != req.IssueID || continued != req.Continue || (first && !continued) != req.Fresh {
		return nil, erp.Conflict
	}
	e, err := s.executionLocked(ctx, req.IssueID)
	if err != nil {
		return nil, erp.IssueExecutionFailed
	}
	return e, nil
}

func (s *service) freshLocked(ctx context.Context, previous *execution, req executionapi.StartRequest, issue workapi.Issue,
	project projectapi.Project, assignee, reviewer teamapi.Agent, repositories []workspace.Repository) (*execution, error) {
	logger := s.log.WithName("Workflow.fresh").WithValues("issue_id", issue.ID)
	cancelActive := false
	if previous != nil {
		accepted := previous.row.Phase == models.ExecutionPhaseAccepted
		cancelled := previous.row.Phase == models.ExecutionPhaseCancelled
		reopened := accepted && issue.Status == models.IssueStatusTodo && !previous.row.Metadata.SettlementPending
		if !previous.retryable() && !reopened && !cancelled {
			return nil, erp.IssueRunning
		}
		if err := verifyIdle(previous); err != nil {
			return nil, err
		}
		cancelActive = !accepted && !cancelled
	}
	number, err := s.store.NextAttemptNumber(ctx, issue.ID)
	if err != nil {
		logger.Error(err, "Store.NextAttemptNumber")
		return nil, erp.IssueExecutionFailed
	}
	row := models.Execution{IssueID: issue.ID, Phase: models.ExecutionPhasePreparing}
	row.Metadata = newMetadata(issue, project, assignee, reviewer, repositories, number)
	row.Metadata.QueuedComments = queuedFrom(issue, number, previous != nil)
	if previous != nil {
		row.Metadata.EscalatedAttemptNumbers = slices.Clone(previous.row.Metadata.EscalatedAttemptNumbers)
		row.Metadata.UncountedAttemptNumbers = slices.Clone(previous.row.Metadata.UncountedAttemptNumbers)
	}
	attempt := models.ExecutionAttempt{Number: number, Key: keyOf(req.Key)}
	row, attempt, err = s.store.StartExecution(ctx, row, attempt, cancelActive)
	if errors.Is(err, store.ErrStale) {
		return nil, erp.Conflict
	}
	if err != nil {
		logger.Error(err, "Store.StartExecution")
		return nil, erp.IssueExecutionFailed
	}
	if previous != nil {
		if err := s.releaseKnowledge(previous.row.ID); err != nil {
			logger.Error(err, "releaseKnowledge", "execution_id", previous.row.ID)
		}
	}
	e, err := s.load(ctx, row)
	if err != nil {
		return nil, erp.IssueExecutionFailed
	}
	e.attempt = attempt
	if previous != nil {
		for _, checkout := range previous.checkouts {
			s.notice(ctx, e, "kept-worktree", "Kept the earlier worktree "+checkout.Dir)
		}
	}
	return e, nil
}

func (s *service) retryLocked(ctx context.Context, e *execution, req executionapi.StartRequest, issue workapi.Issue,
	project projectapi.Project, assignee, reviewer teamapi.Agent, repositories []workspace.Repository) (*execution, error) {
	if err := s.retryError(ctx, e, issue, project, assignee, reviewer); err != nil {
		return nil, err
	}
	number, err := s.store.NextAttemptNumber(ctx, issue.ID)
	if err != nil {
		s.log.WithName("Workflow.retry").Error(err, "Store.NextAttemptNumber")
		return nil, erp.IssueExecutionFailed
	}
	// Work that was only interrupted goes on in the same review loop: a stop,
	// a restart or a provider limit must not buy more review rounds.
	resumed := e.row.Metadata.Cause == models.ExecutionCauseEscalation || interrupts(e.row.Metadata.Cause) || e.row.Phase == models.ExecutionPhaseInterrupted
	e.row.Metadata.Error, e.row.Metadata.Rejection = "", nil
	if !resumed {
		e.row.Metadata.ReviewRounds = 0
	}
	e.row.Metadata.Cause = ""
	if request := e.row.Metadata.Request; e.prepared() && (request.Title != issue.Title || request.Description != issue.Description) {
		e.changeObjective(issue)
	}
	if !e.prepared() {
		// Worktrees that are already bound stay; an execution that continues
		// earlier work holds the change in them.
		e.row.Metadata.Repositories = bindable(e.row.Metadata.Repositories[:len(e.checkouts)], repositories)
		e.row.Metadata.Request = requestOf(issue, assignee, reviewer)
		snapshot := project.Metadata
		e.row.Metadata.Project = &snapshot
		e.assignee.agent, e.reviewer.agent = assignee, reviewer
		e.project = project
	}
	e.assignee.agent.Model, e.reviewer.agent.Model = assignee.Model, reviewer.Model
	e.assignee.model, e.reviewer.model = assignee.Model, reviewer.Model
	e.transition(models.ExecutionPhasePreparing, "Starting")
	e.attempt = models.ExecutionAttempt{Number: number, Key: keyOf(req.Key)}
	e.trace, e.turnSeq, e.dispatched = nil, 0, false
	if err := s.persistLocked(e); err != nil {
		return nil, err
	}
	if len(e.row.Metadata.ObjectiveChangedFor) > 0 {
		s.notice(ctx, e, "objective-changed", "The Director changed the issue's title or description after the work began. The work continues in the same worktrees: both agents receive the new text, and an earlier submission is checked against it again")
	}
	return e, nil
}

// changeObjective makes the edited issue the objective of the work in
// progress. Both sessions hold the earlier text, so each is told once, and a
// submission made against it returns to the assignee.
func (e *execution) changeObjective(issue workapi.Issue) {
	metadata := &e.row.Metadata
	metadata.Request.Title, metadata.Request.Description = issue.Title, issue.Description
	metadata.ObjectiveChangedFor = []models.Duty{models.DutyAssignee, models.DutyReviewer}
	metadata.Submitted = false
	dropApproval(metadata)
	e.issue = issue
}

func (s *service) retryError(ctx context.Context, e *execution, issue workapi.Issue, project projectapi.Project, assignee, reviewer teamapi.Agent) error {
	if !e.retryable() {
		return erp.IssueRunning
	}
	request := e.row.Metadata.Request
	if len(e.checkouts) > 0 {
		repositories, err := scoped(project.Repositories, issue.Scope)
		if err != nil {
			return err
		}
		linked := make([]int64, 0, len(repositories))
		for _, repository := range repositories {
			linked = append(linked, repository.ID)
		}
		bound := make([]int64, 0, len(e.row.Metadata.Repositories))
		for _, repository := range e.row.Metadata.Repositories {
			bound = append(bound, repository.RepositoryID)
		}
		slices.Sort(linked)
		slices.Sort(bound)
		if !slices.Equal(linked, bound) || request.WorkspacePolicy != issue.WorkspacePolicy || request.CommitPolicy != issue.CommitPolicy ||
			request.BaseBranch != issue.Scope.BaseBranch {
			return erp.IssueRetryChanged
		}
	}
	if e.row.Metadata.Cause == models.ExecutionCauseEscalation {
		pending, err := s.pendingCount(ctx, e)
		if err != nil {
			return err
		}
		if pending == 0 {
			return erp.IssueEscalationNeedsDecision
		}
	}
	if !e.prepared() {
		return nil
	}
	if !e.assignee.still(assignee) || !e.reviewer.still(reviewer) {
		return erp.IssueRetryChanged
	}
	if e.failedAttempts() >= maxAttempts {
		return erp.IssueAttemptsExhausted
	}
	return nil
}

// still reports whether an agent can go on as this participant. The harness it
// joined with is on the participant; the profile can have changed since.
func (m *member) still(a teamapi.Agent) bool {
	return sameAgent(m.agent, a) && (m.row.ID == 0 || m.row.Harness == a.Harness)
}

func sameAgent(a, b teamapi.Agent) bool {
	return a.ID == b.ID && a.Username == b.Username && a.Harness == b.Harness && a.RoleID == b.RoleID &&
		a.Metadata.KnowledgeRoot == b.Metadata.KnowledgeRoot &&
		slices.Equal(a.Metadata.Languages, b.Metadata.Languages) &&
		slices.Equal(a.Metadata.Assigned, b.Metadata.Assigned) &&
		slices.Equal(a.Metadata.AssignedGroups, b.Metadata.AssignedGroups)
}

// failedAttempts counts the attempts in the current worktrees that the agents
// themselves failed. Escalated and interrupted attempts are not among them.
func (e *execution) failedAttempts() int {
	n := 0
	for number := e.firstAttempt(); number <= e.attempt.Number; number++ {
		if !slices.Contains(e.row.Metadata.EscalatedAttemptNumbers, number) && !slices.Contains(e.row.Metadata.UncountedAttemptNumbers, number) {
			n++
		}
	}
	return n
}

func (s *service) assignment(ctx context.Context, issue workapi.Issue) (teamapi.Agent, teamapi.Agent, error) {
	logger := s.log.WithName("Workflow.assignment").WithValues("issue_id", issue.ID)
	var none teamapi.Agent
	if strings.TrimSpace(issue.Title) == "" {
		return none, none, fmt.Errorf("%w: issue title is required", erp.IssueInvalid)
	}
	if len(issue.Title)+len(issue.Description) > collaborationapi.MaxMessageBytes*4 {
		return none, none, fmt.Errorf("%w: issue text is too long", erp.IssueInvalid)
	}
	if issue.AssigneeID == nil || issue.ReviewerID == nil || *issue.AssigneeID == *issue.ReviewerID {
		return none, none, erp.IssueAssignmentRequired
	}
	agents := make([]teamapi.Agent, 0, 2)
	for _, id := range []int64{*issue.AssigneeID, *issue.ReviewerID} {
		agent, err := s.store.AgentWithRole(ctx, id)
		if errors.Is(err, store.ErrMissing) {
			return none, none, erp.IssueAssignmentRequired
		}
		if err != nil {
			logger.Error(err, "Store.AgentWithRole", "agent_id", id)
			return none, none, erp.IssueExecutionFailed
		}
		if agent.Status != models.AgentStatusActive {
			return none, none, erp.IssueAssignmentRequired
		}
		root, err := s.builder.KnowledgeRoot(ctx, agent)
		if err != nil {
			logger.Error(err, "ContextBuilder.KnowledgeRoot", "agent_id", id)
			return none, none, err
		}
		if strings.TrimSpace(root) == "" {
			return none, none, erp.IssueKnowledgeRequired
		}
		agent.Metadata.KnowledgeRoot = root
		agents = append(agents, agent)
	}
	return agents[0], agents[1], nil
}

// scoped keeps the linked repositories that the issue's scope names, in link
// order. An empty scope keeps every linked repository.
func scoped(linked []models.Repository, scope models.IssueScope) ([]models.Repository, error) {
	if len(scope.RepositoryIDs) == 0 {
		return linked, nil
	}
	wanted := slices.Compact(slices.Sorted(slices.Values(scope.RepositoryIDs)))
	out := make([]models.Repository, 0, len(wanted))
	for _, repository := range linked {
		if slices.Contains(wanted, repository.ID) {
			out = append(out, repository)
		}
	}
	if len(out) != len(wanted) {
		return nil, fmt.Errorf("%w: a repository chosen for this issue is no longer linked to the project; choose the issue's repositories again", erp.IssueScopeInvalid)
	}
	return out, nil
}

func (s *service) resolveRepositories(ctx context.Context, linked []models.Repository) ([]workspace.Repository, error) {
	if len(linked) == 0 || len(linked) > projectapi.MaxRepositories {
		return nil, fmt.Errorf("%w: link 1 to %d repositories", erp.IssueRepositoryRequired, projectapi.MaxRepositories)
	}
	out := make([]workspace.Repository, 0, len(linked))
	seen := map[string]bool{}
	for _, repository := range linked {
		path, err := workspace.Resolve(ctx, repository.LocalPath)
		if err != nil {
			return nil, fmt.Errorf("%w: repository %s: %w", erp.IssueRepositoryRequired, repository.Name, err)
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		name := repository.Name
		if strings.TrimSpace(name) == "" {
			name = filepath.Base(path)
		}
		out = append(out, workspace.Repository{ID: repository.ID, Name: name, Path: path})
	}
	return out, nil
}

func newMetadata(issue workapi.Issue, project projectapi.Project, assignee, reviewer teamapi.Agent,
	repositories []workspace.Repository, attempt int) models.ExecutionMetadata {
	snapshot := project.Metadata
	return models.ExecutionMetadata{
		Request:            requestOf(issue, assignee, reviewer),
		Project:            &snapshot,
		Repositories:       initialRepositories(repositories),
		Detail:             "Starting",
		FirstAttemptNumber: attempt,
	}
}

func requestOf(issue workapi.Issue, assignee, reviewer teamapi.Agent) models.ExecutionRequest {
	return models.ExecutionRequest{
		Title:           issue.Title,
		Description:     issue.Description,
		AssigneeID:      assignee.ID,
		ReviewerID:      reviewer.ID,
		WorkspacePolicy: issue.WorkspacePolicy,
		CommitPolicy:    issue.CommitPolicy,
		BaseBranch:      issue.Scope.BaseBranch,
		Context:         issue.Scope.Context,
	}
}

func initialRepositories(repositories []workspace.Repository) []models.ExecutionRepository {
	return bindable(nil, repositories)
}

// bindable keeps the worktrees that are bound, in their order, and adds an
// entry without one for every other repository.
func bindable(bound []models.ExecutionRepository, repositories []workspace.Repository) []models.ExecutionRepository {
	out := append(make([]models.ExecutionRepository, 0, len(repositories)), bound...)
	for _, repository := range repositories {
		if !slices.ContainsFunc(bound, func(r models.ExecutionRepository) bool { return r.RepositoryID == repository.ID }) {
			out = append(out, models.ExecutionRepository{RepositoryID: repository.ID})
		}
	}
	return out
}

func queuedFrom(issue workapi.Issue, attempt int, carried bool) []models.ExecutionQueuedComment {
	queued := make([]models.ExecutionQueuedComment, 0, len(issue.Comments))
	for _, comment := range issue.Comments {
		queued = append(queued, models.ExecutionQueuedComment{CommentID: comment.ID, AttemptNumber: attempt, Carried: carried})
	}
	return queued
}

func keyOf(key string) *string {
	if key == "" {
		return nil
	}
	return &key
}
