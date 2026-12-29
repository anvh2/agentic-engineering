package workflow

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	observabilityapi "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

const maxObservedEvents = 2000

func (s *service) Get(ctx context.Context, issueID int64) (executionapi.Execution, error) {
	var none executionapi.Execution
	s.mu.Lock()
	e, err := s.executionLocked(ctx, issueID)
	if err != nil {
		s.mu.Unlock()
		return none, erp.IssueExecutionFailed
	}
	if e == nil {
		s.mu.Unlock()
		return none, nil
	}
	view, err := s.view(ctx, e)
	s.mu.Unlock()
	if err != nil {
		return none, err
	}
	for i := range view.Repositories {
		s.restorePatchPreview(&view.Repositories[i])
	}
	s.assessDelivery(ctx, &view)
	return view, nil
}

func (s *service) List(ctx context.Context) ([]executionapi.Execution, error) {
	logger := s.log.WithName("Workflow.List")
	rows, err := s.store.Executions(ctx)
	if err != nil {
		logger.Error(err, "Store.Executions")
		return nil, erp.IssueExecutionFailed
	}
	var issueIDs []int64
	for _, row := range rows {
		if !slices.Contains(issueIDs, row.IssueID) {
			issueIDs = append(issueIDs, row.IssueID)
		}
	}
	views := make([]executionapi.Execution, 0, len(issueIDs))
	for _, issueID := range issueIDs {
		view, err := s.listed(ctx, issueID)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	slices.SortFunc(views, func(a, b executionapi.Execution) int { return cmp.Compare(a.IssueKey, b.IssueKey) })
	return views, nil
}

func (s *service) listed(ctx context.Context, issueID int64) (executionapi.Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.executionLocked(ctx, issueID)
	if err != nil || e == nil {
		return executionapi.Execution{}, erp.IssueExecutionFailed
	}
	view, err := s.view(ctx, e)
	view.Commands = []executionapi.Command{}
	return view, err
}

func (s *service) IssueState(ctx context.Context, issueID int64) observabilityapi.IssueState {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.executionLocked(ctx, issueID)
	if err != nil || e == nil {
		return observabilityapi.IssueState{}
	}
	return observabilityapi.IssueState{
		Key:            e.issue.Key,
		Title:          e.row.Metadata.Request.Title,
		Phase:          string(e.row.Phase),
		Active:         e.running,
		AwaitingReview: e.row.Phase == models.ExecutionPhaseInReview,
		Attempt:        e.attempt.Number,
		Assignee:       string(e.assignee.agent.Harness),
		Reviewer:       string(e.reviewer.agent.Harness),
		Repositories:   len(e.row.Metadata.Repositories),
	}
}

func (s *service) WhileEditable(issueID int64, edit func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.executionLocked(s.ctx, issueID)
	if err != nil {
		return erp.IssueExecutionFailed
	}
	if e != nil && (e.running || e.row.Phase == models.ExecutionPhaseInReview) {
		return erp.IssueRunning
	}
	return edit()
}

func (s *service) WhileIdle(issueID int64, complete func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return erp.IssueRunning
	}
	e, err := s.executionLocked(s.ctx, issueID)
	if err != nil {
		return erp.IssueExecutionFailed
	}
	if e != nil && e.running {
		return erp.IssueCompletionNotAllowed
	}
	if e != nil {
		if err := verifyIdle(e); err != nil {
			s.log.WithName("Workflow.WhileIdle").Error(err, "manual completion refused", "issue_id", issueID)
			return err
		}
	}
	if err := complete(); err != nil {
		return err
	}
	s.notify(issueID)
	return nil
}

func (s *service) snapshot(e *execution) executionapi.Execution {
	view := executionapi.Execution{
		Execution:       e.row,
		IssueKey:        e.issue.Key,
		ProjectID:       e.issue.ProjectID,
		Title:           e.row.Metadata.Request.Title,
		Attempt:         e.attempt.Number,
		Active:          e.running,
		MaxReviewRounds: s.maxRounds,
		AttemptsLeft:    max(maxAttempts-e.failedAttempts(), 0),
		Assignee:        agentRef(&e.assignee),
		Reviewer:        agentRef(&e.reviewer),
		Repositories:    []executionapi.RepositoryState{},
		Runs:            []executionapi.Turn{},
		Commands:        []executionapi.Command{},
		Verification:    executionapi.Verification{Tests: executionapi.TestStateMissing, Checks: []executionapi.Check{}},
	}
	view.Metadata = cloneMetadata(e.row.Metadata)
	for _, r := range view.Metadata.Repositories {
		state := executionapi.RepositoryState{Checkout: r, AssigneeDir: r.Dir}
		for _, linked := range e.project.Repositories {
			if linked.ID == r.RepositoryID {
				state.Name, state.Path = linked.Name, linked.LocalPath
			}
		}
		view.Repositories = append(view.Repositories, state)
	}
	return view
}

func (s *service) view(ctx context.Context, e *execution) (executionapi.Execution, error) {
	logger := s.log.WithName("Workflow.view").WithValues("issue_id", e.row.IssueID)
	view := s.snapshot(e)
	rows, err := s.store.IssueExecutions(ctx, e.row.IssueID)
	if err != nil {
		logger.Error(err, "Store.IssueExecutions")
		return view, erp.IssueExecutionFailed
	}
	lineage, err := s.lineage(ctx, e.row)
	if err != nil {
		return view, erp.IssueExecutionFailed
	}
	var (
		observed []models.ExecutionEvent
		worked   []executionapi.Turn
	)
	for _, row := range rows {
		turns, err := s.store.Turns(ctx, row.ID, maxHistoryTurns)
		if err != nil {
			logger.Error(err, "Store.Turns", "execution_id", row.ID)
			return view, erp.IssueExecutionFailed
		}
		slices.Reverse(turns)
		view.Runs = append(view.Runs, turns...)
		events, err := s.executionEvents(ctx, row.ID)
		if err != nil {
			return view, erp.IssueExecutionFailed
		}
		view.Commands = append(view.Commands, commandsOf(events, turns)...)
		if slices.ContainsFunc(lineage, func(r models.Execution) bool { return r.ID == row.ID }) {
			observed, worked = append(observed, events...), append(worked, turns...)
		}
	}
	view.Verification = verify(observed, worked)
	view.Verification.Unobserved = unobserved(view.Metadata.Submission, view.Verification.Checks)
	view.Commands = view.Commands[max(len(view.Commands)-maxCommands, 0):]
	var historical []executionapi.Turn
	for _, run := range view.Runs {
		if run.AttemptNumber != view.Attempt {
			historical = append(historical, run)
		}
	}
	view.Metrics = executionapi.Metrics{Current: aggregate(currentRuns(view)), Historical: aggregate(historical)}
	if view.PendingComments, err = s.pendingCount(ctx, e); err != nil {
		return view, erp.IssueExecutionFailed
	}
	return view, nil
}

func (s *service) executionEvents(ctx context.Context, executionID int64) ([]models.ExecutionEvent, error) {
	events, err := s.store.RecentExecutionEvents(ctx, executionID, maxObservedEvents)
	if err != nil {
		s.log.WithName("Workflow.executionEvents").Error(err, "Store.RecentExecutionEvents", "execution_id", executionID)
		return nil, err
	}
	return events, nil
}

func (s *service) assessDelivery(ctx context.Context, view *executionapi.Execution) {
	logger := s.log.WithName("Workflow.assessDelivery")
	if view.Phase != models.ExecutionPhaseInReview && view.Phase != models.ExecutionPhaseAccepted {
		return
	}
	for i := range view.Repositories {
		repository := &view.Repositories[i]
		if len(repository.Checkout.Files) == 0 {
			continue
		}
		if view.Metadata.Request.WorkspacePolicy == models.WorkspacePolicyCurrent {
			repository.Delivery = workspace.DeliveryInPlace
			continue
		}
		files := make([]workspace.File, len(repository.Checkout.Files))
		for j, f := range repository.Checkout.Files {
			files[j] = workspace.File{Path: f.Path, Status: f.Status, Added: f.Added, Deleted: f.Deleted}
		}
		delivery, err := workspace.CheckDelivery(ctx, repository.Path, repository.Checkout.SnapshotCommit, files)
		if errors.Is(err, context.Canceled) {
			return
		}
		if err != nil {
			logger.Error(err, "workspace.CheckDelivery", "repository_id", repository.Checkout.RepositoryID)
			continue
		}
		repository.Delivery = delivery
	}
}

func commandsOf(events []models.ExecutionEvent, turns []executionapi.Turn) []executionapi.Command {
	byID := make(map[int64]executionapi.Turn, len(turns))
	for _, turn := range turns {
		byID[turn.ID] = turn
	}
	out := []executionapi.Command{}
	for _, event := range events {
		turn, known := byID[event.TurnID]
		if !known {
			continue
		}
		for _, o := range event.Payload {
			executed := o.Kind == models.ObservationKindCommand
			if !executed && (o.Kind != models.ObservationKindDenied || o.Command == "") {
				continue
			}
			out = append(out, executionapi.Command{
				TurnID:     turn.ID,
				Duty:       turn.Participant.Duty,
				AgentName:  turn.Participant.Username,
				Command:    o.Command,
				ExitCode:   o.ExitCode,
				Failed:     o.Failed,
				Succeeded:  o.Succeeded,
				Background: o.Background,
				Test:       executed && isTestCommand(o.Command),
				Output:     o.Output,
				Source:     o.Source,
				BatchIndex: o.BatchIndex,
				BatchSize:  o.BatchSize,
			})
		}
	}
	return out
}

func currentRuns(view executionapi.Execution) []executionapi.Turn {
	return slices.DeleteFunc(slices.Clone(view.Runs), func(t executionapi.Turn) bool { return t.AttemptNumber != view.Attempt })
}

func aggregate(runs []executionapi.Turn) executionapi.Aggregate {
	a := executionapi.Aggregate{Turns: len(runs), Purposes: []executionapi.PurposeCount{}}
	index := map[string]int{}
	for _, run := range runs {
		purpose := purposeOf(run)
		i, seen := index[purpose]
		if !seen {
			i = len(a.Purposes)
			index[purpose] = i
			a.Purposes = append(a.Purposes, executionapi.PurposeCount{Purpose: purpose})
		}
		a.Purposes[i].Turns++
		if run.Status == models.TurnStatusRunning {
			continue
		}
		a.Finished++
		complete := len(run.Usage) > 0
		for _, u := range run.Usage {
			complete = complete && u.Coverage != models.UsageCoveragePartial
			a.CacheRead += value(u.CacheRead)
			a.CacheWrite += value(u.CacheWrite)
			a.Output += value(u.Output)
			if u.UncachedInput != nil && u.CacheRead != nil && (u.Harness == models.HarnessCodex || u.CacheWrite != nil) {
				a.Input += *u.UncachedInput + *u.CacheRead + value(u.CacheWrite)
			}
		}
		if complete {
			a.Reported++
		}
	}
	return a
}

func value(n *int64) int64 {
	if n == nil {
		return 0
	}
	return *n
}

func agentRef(m *member) executionapi.AgentRef {
	return executionapi.AgentRef{
		ID:       m.agent.ID,
		Name:     m.agent.Name,
		Username: m.agent.Username,
		Role:     m.agent.Role.Name,
		Harness:  cmp.Or(m.row.Harness, m.agent.Harness),
		Model:    m.agent.Model,
		Duty:     m.duty,
	}
}

func cloneMetadata(metadata models.ExecutionMetadata) models.ExecutionMetadata {
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return models.ExecutionMetadata{}
	}
	var out models.ExecutionMetadata
	if err := json.Unmarshal(encoded, &out); err != nil {
		return models.ExecutionMetadata{}
	}
	return out
}
