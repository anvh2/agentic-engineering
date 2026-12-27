package objective

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	api "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	// dispatchTimeout bounds one look at an objective.
	dispatchTimeout = time.Minute
	// providerRetryDelay is the wait after a provider first refused an
	// execution; it doubles with each refusal in a row up to
	// maxProviderRetryDelay, and after maxProviderRetries the Owner decides.
	providerRetryDelay    = 15 * time.Minute
	maxProviderRetryDelay = 4 * time.Hour
	maxProviderRetries    = 6
)

// startNamespace derives the idempotency key of an orchestrated start, so a
// repeated look at an objective (a duplicated notification, a restart) replays
// the same start instead of launching a second execution.
var startNamespace = uuid.MustParse("6f2d4c1e-8b0a-4f39-9a57-2b6c3e1d7a40")

// StartKey is the workflow idempotency key of the orchestrated start of an
// issue of the objective with UID uid. An imported objective has its plan's
// UID, so the text keeps the word that made the keys already stored.
func StartKey(uid string, issueID int64) string {
	return uuid.NewSHA1(startNamespace, fmt.Appendf(nil, "plan:%s:issue:%d", uid, issueID)).String()
}

// resumeKey is the idempotency key of resuming an interrupted attempt.
func resumeKey(executionID int64, attempt int) string {
	return uuid.NewSHA1(startNamespace, fmt.Appendf(nil, "resume:%d:attempt:%d", executionID, attempt)).String()
}

// IssueChanged is the issue change notification. It never blocks: the worker
// looks at the objectives the issue concerns.
func (s *Service) IssueChanged(issueID int64) {
	s.mu.Lock()
	s.issues[issueID] = struct{}{}
	s.mu.Unlock()
	s.signal()
}

func (s *Service) enqueue(id int64) {
	s.mu.Lock()
	s.objectives[id] = struct{}{}
	s.mu.Unlock()
	s.signal()
}

func (s *Service) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// work looks at one objective at a time, so two notifications never start the
// same issue twice. It sleeps until something changes or a provider retry is
// due, and polls nothing.
func (s *Service) work() {
	defer s.stopped.Done()
	s.reconcile()
	for {
		s.drain()
		timer := time.NewTimer(s.nextRetry())
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return
		case <-s.wake:
		case <-timer.C:
		}
		timer.Stop()
	}
}

func (s *Service) reconcile() {
	logger := s.log.WithName("Service.reconcile")
	ctx, cancel := context.WithTimeout(s.ctx, dispatchTimeout)
	defer cancel()
	objectives, err := s.store.RunningObjectives(ctx)
	if err != nil {
		logger.Error(err, "Store.RunningObjectives")
		return
	}
	for _, objective := range objectives {
		s.enqueue(objective.ID)
	}
}

// nextRetry is how long the worker may sleep.
func (s *Service) nextRetry() time.Duration {
	next := maxProviderRetryDelay
	for _, due := range s.retries {
		next = min(next, max(time.Until(due), 0))
	}
	return next
}

// drain looks at every objective that is pending, affected by a changed issue
// or due for a provider retry, until none is left.
func (s *Service) drain() {
	logger := s.log.WithName("Service.drain")
	for s.ctx.Err() == nil {
		s.mu.Lock()
		objectives, issues := s.objectives, s.issues
		s.objectives, s.issues = map[int64]struct{}{}, map[int64]struct{}{}
		s.mu.Unlock()
		for id, due := range s.retries {
			if !time.Now().Before(due) {
				delete(s.retries, id)
				objectives[id] = struct{}{}
			}
		}
		for issue := range issues {
			affected, err := s.store.AffectedObjectives(s.ctx, issue)
			if err != nil {
				logger.Error(err, "Store.AffectedObjectives", "issue_id", issue)
				continue
			}
			for _, id := range affected {
				objectives[id] = struct{}{}
			}
		}
		if len(objectives) == 0 {
			return
		}
		for id := range objectives {
			s.dispatch(id)
		}
	}
}

// dispatch records the integrations and notes of an approved objective and,
// while it runs, starts the planned issues that are ready and resumes the ones
// something outside the work interrupted.
func (s *Service) dispatch(id int64) {
	logger := s.log.WithName("Service.dispatch").WithValues("objective_id", id)
	ctx, cancel := context.WithTimeout(models.WithActor(s.ctx, models.ActorRuntime), dispatchTimeout)
	defer cancel()
	s.dispatching.Lock()
	defer s.dispatching.Unlock()
	objective, err := s.store.Objective(ctx, id)
	if errors.Is(err, context.Canceled) {
		return
	}
	if err != nil {
		logger.Error(err, "Store.Objective")
		return
	}
	running := objective.Orchestration == models.OrchestrationRunning
	if objective.Approval == nil || !running && objective.Orchestration != models.OrchestrationPaused {
		return
	}
	if s.integrate(ctx, objective.Issues) {
		if objective, err = s.store.Objective(ctx, id); err != nil {
			logger.Error(err, "Store.Objective")
			return
		}
	}
	current := s.current(ctx, objective)
	s.observe(ctx, objective, current)
	if !running {
		return
	}
	for _, issue := range objective.Issues {
		if !issue.Planned || issue.Status == models.IssueStatusDone {
			continue
		}
		if execution, found := current[issue.ID]; found {
			s.resume(ctx, objective, issue, execution)
			continue
		}
		if !ready(issue) {
			continue
		}
		started, err := s.executions.Start(ctx, executionapi.StartRequest{IssueID: issue.ID, Key: StartKey(objective.UID, issue.ID)})
		if err != nil {
			logger.Error(err, "Executions.Start", "issue_id", issue.ID)
			continue
		}
		logger.Info("started a ready issue", "issue", issue.Key, "execution_id", started.ID)
	}
}

// ready reports whether Antra may start an issue that never ran: planned, in
// To Do, with an assignee and a different reviewer, and waiting for nothing.
func ready(issue api.Issue) bool {
	return issue.Planned && issue.Status == models.IssueStatusTodo && issue.ExecutionID == 0 && len(issue.Waiting) == 0 &&
		issue.AssigneeID != nil && issue.ReviewerID != nil && *issue.AssigneeID != *issue.ReviewerID
}

// current reads the execution of each planned issue that has one.
func (s *Service) current(ctx context.Context, objective api.Objective) map[int64]executionapi.Execution {
	logger := s.log.WithName("Service.current").WithValues("objective_id", objective.ID)
	executions := map[int64]executionapi.Execution{}
	for _, issue := range objective.Issues {
		if !issue.Planned || issue.ExecutionID == 0 {
			continue
		}
		execution, err := s.executions.Get(ctx, issue.ID)
		if err != nil {
			logger.Error(err, "Executions.Get", "issue_id", issue.ID)
		}
		// The issue has an execution even when it could not be read, so it is
		// never started a second time.
		executions[issue.ID] = execution
	}
	return executions
}

// integrate looks for each reviewed change in its target branch, and reports
// whether it found one more. Issues that wait for it may then start, also in
// other objectives.
func (s *Service) integrate(ctx context.Context, issues []api.Issue) bool {
	found := false
	for _, issue := range issues {
		if !issue.Planned || !issue.Reviewed || issue.Integrated {
			continue
		}
		checks, err := s.executions.Integrate(ctx, issue.ID, "")
		if err != nil {
			// The workflow logged it; the dependents keep waiting.
			continue
		}
		if slices.ContainsFunc(checks, func(check executionapi.IntegrationCheck) bool { return !check.Integrated }) {
			continue
		}
		found = true
		// Another objective may wait for it, and may have been looked at before.
		s.IssueChanged(issue.ID)
	}
	return found
}

// resume goes on with an execution that something outside the work stopped:
// the application ended, or the provider refused. The attempt does not count,
// and its agents, sessions, worktrees and stage stay. Every other stop waits
// for the Lead or the Owner.
func (s *Service) resume(ctx context.Context, objective api.Objective, issue api.Issue, execution executionapi.Execution) {
	logger := s.log.WithName("Service.resume").WithValues("objective_id", objective.ID, "issue_id", issue.ID)
	due, ok := resumeAt(objective, execution)
	if !ok {
		return
	}
	if time.Now().Before(due) {
		if earlier, waiting := s.retries[objective.ID]; !waiting || due.Before(earlier) {
			s.retries[objective.ID] = due
		}
		return
	}
	started, err := s.executions.Start(ctx, executionapi.StartRequest{IssueID: issue.ID, Key: resumeKey(execution.ID, execution.Attempt)})
	if err != nil {
		logger.Error(err, "Executions.Start")
		return
	}
	logger.Info("resumed an interrupted execution", "issue", issue.Key, "execution_id", started.ID, "attempt", started.Attempt)
}

// resumeAt says when an interrupted execution may go on, and whether Antra
// does it at all. An execution from before the objective was imported belongs
// to work nobody approved as an objective yet, so a person continues it.
func resumeAt(objective api.Objective, execution executionapi.Execution) (time.Time, bool) {
	if execution.ID == 0 || execution.Active || !halted(execution.Phase) {
		return time.Time{}, false
	}
	for _, event := range objective.Events {
		if event.Kind == models.ObjectiveEventKindImported && execution.CreatedAt.Before(event.CreatedAt) {
			return time.Time{}, false
		}
	}
	cause := execution.Metadata.Cause
	if cause == models.ExecutionCauseShutdown || cause == "" && execution.Phase == models.ExecutionPhaseInterrupted {
		return execution.UpdatedAt, true
	}
	if cause != models.ExecutionCauseProviderLimit && cause != models.ExecutionCauseProviderError {
		return time.Time{}, false
	}
	refusals := 0
	for number := execution.Attempt; slices.Contains(execution.Metadata.UncountedAttemptNumbers, number); number-- {
		refusals++
	}
	if refusals > maxProviderRetries {
		return time.Time{}, false
	}
	delay := min(providerRetryDelay<<max(refusals-1, 0), maxProviderRetryDelay)
	return execution.UpdatedAt.Add(delay), true
}

// halted reports whether an execution ended without a result. The workflow
// records a provider's refusal as FAILED too; the cause tells them apart.
func halted(phase models.ExecutionPhase) bool {
	return phase == models.ExecutionPhaseFailed || phase == models.ExecutionPhaseStopped || phase == models.ExecutionPhaseInterrupted
}

// Orchestrate resumes, pauses or stops the start of ready issues. Stop also
// stops the running executions. An agent may pause and stop, and resumes only
// what an agent halted: what the Owner halted, the Owner resumes.
func (s *Service) Orchestrate(ctx context.Context, id int64, state models.Orchestration, by api.By) (api.Objective, error) {
	logger := s.log.WithName("Service.Orchestrate").WithValues("objective_id", id, "state", state)
	if state != models.OrchestrationRunning && state != models.OrchestrationPaused && state != models.OrchestrationStopped {
		return api.Objective{}, erp.Invalidf("orchestration is RUNNING, PAUSED or STOPPED")
	}
	s.dispatching.Lock()
	defer s.dispatching.Unlock()
	objective, err := s.Get(ctx, id)
	if err != nil {
		return api.Objective{}, err
	}
	if objective.Stage == api.StageDraft || objective.Stage == api.StageAccepted {
		return api.Objective{}, erp.Conflictf("%s is %s; the Owner approves an objective before its work runs", objective.Key, strings.ToLower(string(objective.Stage)))
	}
	if objective.Orchestration == state {
		return objective, nil
	}
	if state == models.OrchestrationRunning && by.Actor != models.ActorHuman && !haltedByAgent(objective.Events) {
		return api.Objective{}, erp.Conflictf("the Owner halted %s, so the Owner resumes it in Antra", objective.Key)
	}
	err = s.store.SetOrchestration(ctx, id, objective.Version, state, by)
	if errors.Is(err, store.ErrStale) {
		return api.Objective{}, erp.Conflictf("%s changed or cannot go from %s to %s; read it again", objective.Key, strings.ToLower(string(objective.Orchestration)), strings.ToLower(string(state)))
	}
	if err != nil {
		logger.Error(err, "Store.SetOrchestration")
		return api.Objective{}, erp.Internal
	}
	if state == models.OrchestrationStopped {
		s.stopExecutions(ctx, objective)
	}
	s.changed(id)
	s.enqueue(id)
	return s.Get(ctx, id)
}

// haltedByAgent reports whether an agent made the latest change of the
// orchestration. An imported objective has none, so the Owner decides.
func haltedByAgent(events []models.ObjectiveEvent) bool {
	for _, event := range slices.Backward(events) {
		if event.Metadata.Orchestration != "" {
			return event.Actor == models.ActorRuntime
		}
	}
	return false
}

// stopExecutions stops every running execution of the objective with the
// workflow's own Stop: the work, worktrees and sessions stay.
func (s *Service) stopExecutions(ctx context.Context, objective api.Objective) {
	logger := s.log.WithName("Service.stopExecutions").WithValues("objective_id", objective.ID)
	for _, issue := range objective.Issues {
		if !issue.Planned || issue.ExecutionID == 0 {
			continue
		}
		current, err := s.executions.Get(ctx, issue.ID)
		if err != nil {
			logger.Error(err, "Executions.Get", "issue_id", issue.ID)
			continue
		}
		if !current.Active {
			continue
		}
		if _, err := s.executions.Stop(ctx, issue.ID); err != nil {
			logger.Error(err, "Executions.Stop", "issue_id", issue.ID)
		}
	}
}

// PlanIssue makes an issue part of the objective's approved work, with the
// issues it waits for. It is what lets Antra start the issue.
func (s *Service) PlanIssue(ctx context.Context, plan api.PlanIssue) error {
	logger := s.log.WithName("Service.PlanIssue").WithValues("objective_id", plan.ObjectiveID, "issue_id", plan.IssueID)
	if slices.Contains(plan.DependsOn, plan.IssueID) {
		return erp.Invalidf("an issue cannot depend on itself")
	}
	objective, err := s.Get(ctx, plan.ObjectiveID)
	if err != nil {
		return err
	}
	// The lock keeps two links from closing a cycle neither can see.
	s.dispatching.Lock()
	defer s.dispatching.Unlock()
	edges, err := s.store.IssueDependencies(ctx, objective.ProjectID)
	if err != nil {
		logger.Error(err, "Store.IssueDependencies")
		return erp.Internal
	}
	edges[plan.IssueID] = plan.DependsOn
	if cyclic(edges) {
		return erp.Invalidf("the dependencies form a cycle")
	}
	err = s.store.PlanIssue(ctx, plan)
	if errors.Is(err, store.ErrStale) {
		return erp.Conflictf("the issue belongs to another objective, or %s is not approved or already accepted; issues are planned under an approved objective", objective.Key)
	}
	if errors.Is(err, store.ErrRevisionPending) {
		return erp.Conflictf("a material change of %s awaits the Owner's approval; new issues are planned after it", objective.Key)
	}
	if errors.Is(err, store.ErrMissing) {
		return erp.Invalidf("the objective, the issue and its dependencies must be in the same project")
	}
	if err != nil {
		logger.Error(err, "Store.PlanIssue")
		return erp.Internal
	}
	s.changed(plan.ObjectiveID)
	s.enqueue(plan.ObjectiveID)
	return nil
}

// cyclic reports whether dependencies loop, which would block the issues on
// the loop for ever.
func cyclic(edges map[int64][]int64) bool {
	const visiting, visited = 1, 2
	state := map[int64]int{}
	var visit func(int64) bool
	visit = func(node int64) bool {
		if state[node] != 0 {
			return state[node] == visiting
		}
		state[node] = visiting
		if slices.ContainsFunc(edges[node], visit) {
			return true
		}
		state[node] = visited
		return false
	}
	for node := range edges {
		if visit(node) {
			return true
		}
	}
	return false
}

// MayStart refuses to start a planned issue while its objective is halted or a
// dependency is neither done nor integrated. A reviewed dependency is looked
// for in its branch first. Every other issue passes.
func (s *Service) MayStart(ctx context.Context, issueID int64) error {
	_, err := s.mayStart(ctx, issueID, false)
	return err
}

// MayStartAfterReview is MayStart for a Lead that takes responsibility for the
// integration of reviewed dependencies Antra did not find in a branch. It
// returns the keys of those it relied on.
func (s *Service) MayStartAfterReview(ctx context.Context, issueID int64) ([]string, error) {
	return s.mayStart(ctx, issueID, true)
}

func (s *Service) mayStart(ctx context.Context, issueID int64, afterReview bool) ([]string, error) {
	logger := s.log.WithName("Service.mayStart").WithValues("issue_id", issueID)
	issue, dependencies, err := s.store.IssueState(ctx, issueID)
	if err == nil && s.integrate(ctx, dependencies) {
		issue, dependencies, err = s.store.IssueState(ctx, issueID)
	}
	if errors.Is(err, store.ErrMissing) {
		return nil, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.IssueState")
		return nil, erp.Internal
	}
	if !issue.Planned {
		if afterReview {
			return nil, erp.Conflictf("%s is not planned work of an objective; a start after review is for issues with dependencies", issue.Key)
		}
		return nil, nil
	}
	objective, err := s.Get(ctx, issue.ObjectiveID)
	if err != nil {
		return nil, err
	}
	if objective.Orchestration != models.OrchestrationRunning {
		return nil, erp.Conflictf("the orchestration of %s is %s; it is resumed before its work starts", objective.Key, strings.ToLower(string(objective.Orchestration)))
	}
	var relied, blocking []string
	for _, dependency := range dependencies {
		if dependency.Released() {
			continue
		}
		if afterReview && dependency.Reviewed {
			relied = append(relied, dependency.Key)
			continue
		}
		blocking = append(blocking, dependency.Key)
	}
	if len(blocking) > 0 {
		return nil, erp.Conflictf("%s waits for %s to be done, or reviewed and integrated", issue.Key, strings.Join(blocking, ", "))
	}
	return relied, nil
}
