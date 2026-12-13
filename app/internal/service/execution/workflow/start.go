package workflow

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/google/uuid"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

func (s *Service) Start(ctx context.Context, req workflowapi.StartRequest) (workflowapi.Execution, error) {
	if len(req.RequestID) > maxRequestIDBytes {
		return workflowapi.Execution{}, fmt.Errorf("%w: request ID is too long", erp.IssueInvalid)
	}
	if err := s.readable(req.IssueID); err != nil {
		return workflowapi.Execution{}, err
	}
	s.mu.Lock()
	original, repeated, err := s.repeatedStartLocked(req)
	s.mu.Unlock()
	if err != nil || repeated {
		return original, err
	}
	issue, err := s.board.WorkingIssue(ctx, req.IssueID)
	if err != nil {
		return workflowapi.Execution{}, s.boardError(err)
	}
	if issue.Status != workmodel.Todo && issue.Status != workmodel.InProgress {
		return workflowapi.Execution{}, erp.IssueInvalid
	}
	req.IssueKey, req.ProjectID, req.Title = issue.IssueKey, issue.Project, issue.Title
	req.Description = issue.Description
	req.WorkspacePolicy, req.CommitPolicy = issue.WorkspacePolicy, issue.CommitPolicy
	req.AssigneeID, req.ReviewerID = issue.Assignee, issue.Reviewer
	assignee, reviewer, err := s.assignment(ctx, req)
	if err != nil {
		return workflowapi.Execution{}, err
	}
	project, err := s.board.WorkingProject(ctx, issue.Project)
	if err != nil {
		return workflowapi.Execution{}, s.boardError(err)
	}
	req.ProjectName = project.Name
	req.Repositories = nil
	for _, r := range project.Repositories {
		repo := workspace.Repository{ID: r.ID, Name: r.Name, Path: r.Path}
		if r.ID == project.DefaultRepository {
			req.Repositories = append([]workspace.Repository{repo}, req.Repositories...)
		} else {
			req.Repositories = append(req.Repositories, repo)
		}
	}
	repositories, err := s.resolveRepositories(ctx, req.Repositories)
	if err != nil {
		return workflowapi.Execution{}, err
	}
	req.Repositories = repositories
	req.Comments = slices.Clone(req.Comments)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return workflowapi.Execution{}, errors.New("application is shutting down")
	}
	if original, repeated, err := s.repeatedStartLocked(req); err != nil || repeated {
		return original, err
	}
	latest, err := s.board.WorkingIssue(ctx, req.IssueID)
	if err != nil {
		return workflowapi.Execution{}, s.boardError(err)
	}
	if latest.Revision != issue.Revision {
		return workflowapi.Execution{}, erp.Conflict
	}
	previous := s.executions[req.IssueID]
	if previous != nil && previous.running {
		return workflowapi.Execution{}, erp.IssueRunning
	}
	if previous != nil && previous.view.Phase == workflowapi.PhaseInReview {
		return workflowapi.Execution{}, erp.IssueAwaitingDirector
	}
	requestedFresh := req.Fresh
	var e *execution
	if previous != nil && previous.view.Phase == workflowapi.PhaseAccepted {
		req.Fresh = true
	}
	if previous != nil && req.Fresh {
		if e, err = s.freshExecution(previous, req, assignee, reviewer, project, latest); err != nil {
			return workflowapi.Execution{}, err
		}
	} else if previous != nil {
		if err := previous.retryError(req, assignee, reviewer); err != nil {
			return workflowapi.Execution{}, err
		}
		e = cloneAttempt(previous)
		e.view.Attempt++
		e.view.Error = ""
		e.rejection = nil
		resumed := previous.view.Cause == workflowapi.CauseEscalation
		if used := e.view.ReviewRounds; used > 0 && resumed {
			s.recordLocked(e, "lifecycle", "Runtime", fmt.Sprintf("Review rounds continue for attempt %d (%d used)", e.view.Attempt, used))
		} else if used > 0 {
			e.view.ReviewRounds = 0
			s.recordLocked(e, "lifecycle", "Runtime", fmt.Sprintf("Review rounds restarted for attempt %d (%d used before)", e.view.Attempt, used))
		}
		if !e.prepared {
			e.reconfigure(req, assignee, reviewer, project)
		} else {
			e.useModels(assignee.Model, reviewer.Model)
		}
		if resumed {
			s.recordLocked(e, "lifecycle", "Director", fmt.Sprintf("Escalation resumed with the Director's decision (attempt %d)", e.view.Attempt))
		} else {
			s.recordLocked(e, "lifecycle", "Director", fmt.Sprintf("Retry requested (attempt %d)", e.view.Attempt))
		}
	} else {
		uid, err := uuid.NewRandom()
		if err != nil {
			return workflowapi.Execution{}, fmt.Errorf("create execution identity: %w", err)
		}
		e = s.newExecution(req, assignee, reviewer, 1)
		e.uid = uid.String()
		projCopy := project
		e.projectSnapshot = &projCopy
		e.queueBoardComments(latest)
		s.recordLocked(e, "lifecycle", "Director", "Execution started (attempt 1)")
	}
	e.requestID = req.RequestID
	if req.RequestID != "" {
		e.requests[req.RequestID] = requestedFresh
	}
	if err := s.admitLocked(e, workflowapi.PhasePreparing); err != nil {
		return workflowapi.Execution{}, err
	}
	if previous != nil && req.Fresh {
		if err := s.abandonLocked(ctx, previous, e); err != nil {
			return workflowapi.Execution{}, err
		}
	}
	s.startWorkerLocked(e)
	s.executions[req.IssueID] = e
	return s.cloneLocked(e), nil
}

func (s *Service) abandonLocked(ctx context.Context, previous, replacement *execution) error {
	err := s.settleObjectives(context.WithoutCancel(ctx), replacement.history...)
	if err != nil && previous.view.Phase != workflowapi.PhaseAccepted {
		previous.version = replacement.version
		if restoreErr := s.persistLocked(previous); restoreErr != nil {
			s.log.Error(restoreErr, "restore the checkpoint of an execution whose fresh start failed", "issue_id", previous.view.IssueID)
		}
		return fmt.Errorf("settle abandoned objective: %w", err)
	}
	if err := s.releaseKnowledgeGeneration(previous, previous.firstAttempt()); err != nil {
		s.log.Error(err, "release abandoned knowledge", "issue_id", previous.view.IssueID)
	}
	return nil
}

func (s *Service) settleObjectives(ctx context.Context, objectiveIDs ...string) error {
	for _, id := range objectiveIDs {
		if id == "" {
			continue
		}
		if err := s.runtime.SettleObjective(ctx, id); err != nil {
			s.log.Error(err, "settle objective", "objective_id", id)
			return err
		}
	}
	return nil
}

func (s *Service) repeatedStartLocked(req workflowapi.StartRequest) (workflowapi.Execution, bool, error) {
	if req.RequestID == "" {
		return workflowapi.Execution{}, false, nil
	}
	for issueID, e := range s.executions {
		fresh, seen := e.requests[req.RequestID]
		if !seen {
			continue
		}
		if issueID != req.IssueID || fresh != req.Fresh {
			return workflowapi.Execution{}, false, erp.Conflict
		}
		return s.cloneLocked(e), true, nil
	}
	return workflowapi.Execution{}, false, nil
}

func (s *Service) freshExecution(previous *execution, req workflowapi.StartRequest,
	assignee, reviewer teamapi.Profile, project projectapi.Project, issue workapi.Issue) (*execution, error) {
	if !previous.retryable() && !(previous.view.Phase == workflowapi.PhaseAccepted && issue.Status == workmodel.Todo && !previous.view.SettlementPending) {
		return nil, erp.IssueRunning
	}
	if err := verifyIdle(previous); err != nil {
		return nil, err
	}
	e := s.newExecution(req, assignee, reviewer, previous.view.Attempt+1)
	e.uid, e.version = previous.uid, previous.version
	e.view.FirstAttempt = e.view.Attempt
	e.view.Runs = slices.Clone(previous.view.Runs)
	e.view.Commands = slices.Clone(previous.view.Commands)
	e.view.Activity = slices.Clone(previous.view.Activity)
	e.view.EscalatedAttempts = slices.Clone(previous.view.EscalatedAttempts)
	e.priorRuns = len(e.view.Runs)
	e.history = slices.Clone(previous.history)
	if previous.view.ObjectiveID != "" {
		e.history = append(e.history, previous.view.ObjectiveID)
	}
	e.receipts = maps.Clone(previous.receipts)
	if e.receipts == nil {
		e.receipts = map[string]commentReceipt{}
	}
	e.requests = maps.Clone(previous.requests)
	if e.requests == nil {
		e.requests = map[string]bool{}
	}
	e.projectSnapshot = &project
	e.snapshotsUnsaved = true
	e.queueBoardComments(issue)
	for i := range e.queued {
		e.queued[i].Carried = true
	}
	s.recordLocked(e, "lifecycle", "Director", fmt.Sprintf("Fresh execution started (attempt %d)", e.view.Attempt))
	for _, checkout := range previous.checkouts {
		s.recordLocked(e, "lifecycle", "Runtime", "Kept the earlier worktree "+checkout.Dir)
	}
	return e, nil
}

func (e *execution) queueBoardComments(issue workapi.Issue) {
	for i, comment := range issue.Comments {
		id := comment.ID
		if id == "" {
			id = uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("%s:legacy:%d", issue.ID, i))).String()
		}
		e.queued = append(e.queued, queuedComment{ID: id, Body: comment.Body, Attempt: e.view.Attempt})
		e.commentsSeen[id] = true
	}
}

func (e *execution) retryable() bool {
	return e.view.Phase == workflowapi.PhaseFailed || e.view.Phase == workflowapi.PhaseStopped || e.view.Phase == workflowapi.PhaseInterrupted
}

func (e *execution) firstAttempt() int {
	return max(e.view.FirstAttempt, 1)
}

func (s *Service) assignment(ctx context.Context, req workflowapi.StartRequest) (teamapi.Profile, teamapi.Profile, error) {
	var none teamapi.Profile
	invalid := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", erp.IssueInvalid, fmt.Sprintf(format, a...))
	}
	if req.IssueID == "" || strings.TrimSpace(req.Title) == "" {
		return none, none, invalid("issue ID and title are required")
	}
	if len(req.Title)+len(req.Description) > collaborationapi.MaxMessageBytes*4 {
		return none, none, invalid("issue text is too long")
	}
	if len(req.Comments) > 50 {
		return none, none, invalid("too many comments to deliver at once")
	}
	if req.AssigneeID == "" || req.ReviewerID == "" || req.AssigneeID == req.ReviewerID {
		return none, none, erp.IssueAssignmentRequired
	}
	agents, err := s.agents.List(ctx)
	if err != nil {
		return none, none, err
	}
	find := func(id string) (teamapi.Profile, bool) {
		for _, profile := range agents {
			if profile.ID == id {
				return profile, true
			}
		}
		return none, false
	}
	assignee, ok := find(req.AssigneeID)
	if !ok {
		return none, none, erp.IssueAssignmentRequired
	}
	reviewer, ok := find(req.ReviewerID)
	if !ok {
		return none, none, erp.IssueAssignmentRequired
	}
	for _, p := range []*teamapi.Profile{&assignee, &reviewer} {
		root, err := s.contextBuilder.KnowledgeRoot(ctx, *p)
		if err != nil {
			return none, none, err
		}
		p.KnowledgeRoot = root
		if strings.TrimSpace(p.KnowledgeRoot) == "" {
			return none, none, erp.IssueKnowledgeRequired
		}
	}
	return assignee, reviewer, nil
}

func (s *Service) resolveRepositories(ctx context.Context, repositories []workspace.Repository) ([]workspace.Repository, error) {
	if len(repositories) == 0 || len(repositories) > projectapi.MaxRepositories {
		return nil, fmt.Errorf("%w: link 1 to %d repositories", erp.IssueRepositoryRequired, projectapi.MaxRepositories)
	}
	out := make([]workspace.Repository, 0, len(repositories))
	seen := map[string]bool{}
	for _, repository := range repositories {
		path, err := workspace.Resolve(ctx, repository.Path)
		if err != nil {
			return nil, fmt.Errorf("%w: repository %s: %w", erp.IssueRepositoryRequired, repository.Name, err)
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		repository.Path = path
		if strings.TrimSpace(repository.Name) == "" {
			repository.Name = filepath.Base(path)
		}
		out = append(out, repository)
	}
	return out, nil
}

func (s *Service) newExecution(req workflowapi.StartRequest, assignee, reviewer teamapi.Profile, attempt int) *execution {
	e := &execution{
		request:      req,
		assignee:     participant{profile: assignee, duty: runtimemodel.DutyAssignee},
		reviewer:     participant{profile: reviewer, duty: runtimemodel.DutyReviewer},
		pending:      map[runtimemodel.Duty][]pendingMessage{},
		commentsSeen: map[string]bool{},
		receipts:     map[string]commentReceipt{},
		requests:     map[string]bool{},

		view: workflowapi.Execution{
			IssueID:         req.IssueID,
			IssueKey:        req.IssueKey,
			ProjectID:       req.ProjectID,
			Title:           req.Title,
			Attempt:         attempt,
			FirstAttempt:    1,
			MaxReviewRounds: s.maxRounds,
			Assignee:        ref(assignee, runtimemodel.DutyAssignee),
			Reviewer:        ref(reviewer, runtimemodel.DutyReviewer),
			Runs:            []workflowapi.Run{},
			Commands:        []workflowapi.Command{},
			Activity:        []workflowapi.Activity{},
			Messages:        []collaborationapi.ConversationMessage{},
			Reviews:         []collaborationapi.Review{},
		},
	}
	e.view.Repositories = repositoryStates(req.Repositories)
	return e
}

func (e *execution) retryError(req workflowapi.StartRequest, assignee, reviewer teamapi.Profile) error {
	if !e.retryable() {
		return erp.IssueRunning
	}
	bound := len(e.checkouts) > 0
	if bound && (!slices.Equal(e.request.Repositories, req.Repositories) ||
		e.request.WorkspacePolicy != req.WorkspacePolicy || e.request.CommitPolicy != req.CommitPolicy) {
		return erp.IssueRetryChanged
	}
	if e.view.Cause == workflowapi.CauseEscalation && e.pendingCount() == 0 {
		return erp.IssueEscalationNeedsDecision
	}
	if !e.prepared {
		return nil
	}
	same := func(a, b teamapi.Profile) bool {
		return a.ID == b.ID && a.Username == b.Username && a.Harness == b.Harness &&
			a.Role == b.Role && a.KnowledgeRoot == b.KnowledgeRoot &&
			slices.Equal(a.Languages, b.Languages) && slices.Equal(a.Assigned, b.Assigned) &&
			slices.Equal(a.AssignedGroups, b.AssignedGroups)
	}
	if !same(e.assignee.profile, assignee) || !same(e.reviewer.profile, reviewer) ||
		e.request.Title != req.Title || e.request.Description != req.Description {
		return erp.IssueRetryChanged
	}
	if e.view.Attempt-e.firstAttempt()+1-e.escalatedSince(e.firstAttempt()) >= maxAttempts {
		return erp.IssueAttemptsExhausted
	}
	return nil
}

func (e *execution) escalatedSince(first int) int {
	n := 0
	for _, attempt := range e.view.EscalatedAttempts {
		if attempt >= first {
			n++
		}
	}
	return n
}

func (e *execution) reconfigure(req workflowapi.StartRequest, assignee, reviewer teamapi.Profile, project projectapi.Project) {
	e.request = req
	e.assignee.profile, e.reviewer.profile = assignee, reviewer
	e.projectSnapshot = &project
	e.view.Title = req.Title
	e.view.Assignee, e.view.Reviewer = ref(assignee, runtimemodel.DutyAssignee), ref(reviewer, runtimemodel.DutyReviewer)
	if len(e.checkouts) > 0 {
		return
	}
	e.view.Repositories = repositoryStates(req.Repositories)
}

func (e *execution) useModels(assignee, reviewer string) {
	e.assignee.profile.Model, e.reviewer.profile.Model = assignee, reviewer
	e.view.Assignee.Model, e.view.Reviewer.Model = assignee, reviewer
}

func repositoryStates(repositories []workspace.Repository) []workflowapi.RepositoryState {
	out := make([]workflowapi.RepositoryState, 0, len(repositories))
	for _, r := range repositories {
		out = append(out, workflowapi.RepositoryState{ID: r.ID, Name: r.Name, Path: r.Path})
	}
	return out
}
