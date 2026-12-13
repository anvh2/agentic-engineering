package workflow

import (
	"context"
	"slices"
	"sort"
	"time"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

// Get returns the issue's full view. An issue never executed in this app
// session has an empty view with no phase.
func (s *Service) Get(ctx context.Context, issueID string) (workflowapi.Execution, error) {
	if view, aside := s.quarantined[issueID]; aside {
		return view, nil
	}
	s.mu.Lock()
	e := s.executions[issueID]
	if e == nil {
		s.mu.Unlock()
		return workflowapi.Execution{}, nil
	}
	view := s.cloneLocked(e)
	history := slices.Clone(e.history)
	s.mu.Unlock()
	for i := range view.Repositories {
		s.restorePatchPreview(&view.Repositories[i])
	}
	return s.hydrate(ctx, view, history, true)
}

// IssueState reports the live lifecycle state the Tracer reads traces against.
func (s *Service) IssueState(issueID string) observabilityapi.IssueState {
	if view, aside := s.quarantined[issueID]; aside {
		return issueState(view)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.executions[issueID]
	if e == nil {
		return observabilityapi.IssueState{}
	}
	state := issueState(e.view)
	state.Active = e.running
	return state
}

func issueState(view workflowapi.Execution) observabilityapi.IssueState {
	return observabilityapi.IssueState{
		Key:            view.IssueKey,
		Title:          view.Title,
		Phase:          string(view.Phase),
		Active:         view.Active,
		AwaitingReview: view.Phase == workflowapi.PhaseInReview,
		Attempt:        view.Attempt,
		Assignee:       view.Assignee.Harness,
		Reviewer:       view.Reviewer.Harness,
		Repositories:   len(view.Repositories),
	}
}

// List returns every execution with runs and usage but without patches,
// commands, activity or messages.
func (s *Service) List(ctx context.Context) ([]workflowapi.Execution, error) {
	s.mu.Lock()
	views := make([]workflowapi.Execution, 0, len(s.executions))
	histories := make(map[string][]string, len(s.executions))
	for issueID, e := range s.executions {
		histories[issueID] = slices.Clone(e.history)
		view := s.cloneLocked(e)
		view.Activity, view.Commands = []workflowapi.Activity{}, []workflowapi.Command{}
		for i := range view.Repositories {
			view.Repositories[i].Patch = ""
		}
		views = append(views, view)
	}
	s.mu.Unlock()
	for _, view := range s.quarantined {
		views = append(views, view)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].IssueKey < views[j].IssueKey })
	for i := range views {
		if views[i].Phase == workflowapi.PhaseQuarantined {
			continue // there is nothing readable to add
		}
		full, err := s.hydrate(ctx, views[i], histories[views[i].IssueID], false)
		if err != nil {
			return nil, err
		}
		full.Messages = []collaborationapi.ConversationMessage{}
		views[i] = full
	}
	return views, nil
}

// ObjectiveChanged notifies the view of the issue that owns an objective. It is
// the collaboration runtime's message observer, which runs after a message
// commits and may run on a goroutine that holds s.mu (a Director comment
// inserts its message under s.mu). It therefore never takes s.mu and never
// blocks: the view is refreshed by refreshObjectives. Durable state is
// unaffected; only the "changed" signal to the desktop is deferred.
func (s *Service) ObjectiveChanged(objectiveID string) {
	s.changedMu.Lock()
	s.changedObjectives[objectiveID] = struct{}{}
	s.changedMu.Unlock()
	select {
	case s.objectiveSignal <- struct{}{}:
	default:
	}
}

// refreshObjectives stamps and announces the views whose objectives received
// messages. Signals are coalesced: every objective recorded before a wake is
// refreshed by it. It runs until the service closes.
func (s *Service) refreshObjectives() {
	defer s.finishWorker()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.objectiveSignal:
		}
		s.changedMu.Lock()
		changed := s.changedObjectives
		s.changedObjectives = map[string]struct{}{}
		s.changedMu.Unlock()
		s.mu.Lock()
		for _, e := range s.executions {
			if _, ok := changed[e.view.ObjectiveID]; ok && e.view.ObjectiveID != "" {
				s.changedLocked(e)
			}
		}
		s.mu.Unlock()
	}
}

// hydrate adds the durable collaboration records to a view. Runs and usage of
// objectives abandoned by fresh starts are included. The Working view retains
// only current objective messages, tasks and reviews; the conversation across
// objectives is read on demand with Conversation, never embedded here. A
// listing skips messages: it does not show them.
func (s *Service) hydrate(ctx context.Context, view workflowapi.Execution, history []string, withMessages bool) (workflowapi.Execution, error) {
	var earlier []runtimeapi.TurnSummary
	for _, objectiveID := range history {
		turns, err := s.runtime.ListTurns(ctx, objectiveID, collaborationapi.MaxReadLimit)
		if err != nil {
			return view, err
		}
		earlier = append(earlier, turns...)
	}
	if view.ObjectiveID == "" {
		applyTurns(&view, earlier)
		applyScope(&view)
		return view, nil
	}
	var err error
	if withMessages {
		messages, err := s.mailbox.ListMessages(ctx, view.ObjectiveID, 0, 0)
		if err != nil {
			return view, err
		}
		for _, m := range messages {
			message := collaborationapi.ConversationMessage{
				Seq:  m.Seq,
				From: m.From,
				To:   m.To,
				Body: m.Body,
				At:   m.CreatedAt.Format(time.RFC3339Nano),
			}
			view.Messages = append(view.Messages, message)
		}
	}
	if view.Reviews, err = s.mailbox.ListReviews(ctx, view.ObjectiveID); err != nil {

		return view, err
	}
	turns, err := s.runtime.ListTurns(ctx, view.ObjectiveID, collaborationapi.MaxReadLimit)
	if err != nil {
		return view, err
	}
	applyTurns(&view, append(earlier, turns...))
	applyScope(&view)
	return view, nil
}

// applyTurns completes the view's runs from their durable turn records.
func applyTurns(view *workflowapi.Execution, turns []runtimeapi.TurnSummary) {
	byTurn := make(map[string]runtimeapi.TurnSummary, len(turns))
	usage := make(map[string][]workflowapi.Usage, len(turns))
	for _, turn := range turns {
		byTurn[turn.TurnID] = turn
		for _, u := range turn.Usage {
			usage[turn.TurnID] = append(usage[turn.TurnID], usageView(u))
		}
	}
	known := make(map[string]bool, len(view.Runs))
	for _, run := range view.Runs {
		known[run.TurnID] = true
	}
	for _, turn := range turns {
		if known[turn.TurnID] {
			continue
		}
		assigned := view.Assignee
		if assigned.ID != turn.AgentID {
			assigned = view.Reviewer
		}
		run := workflowapi.Run{
			TurnID:       turn.TurnID,
			Attempt:      view.Attempt,
			Duty:         assigned.Duty,
			AgentID:      turn.AgentID,
			AgentName:    turn.Name,
			Harness:      assigned.Harness,
			Purpose:      "Recovered run",
			StartedAt:    turn.StartedAt.Format(time.RFC3339Nano),
			FinalText:    turn.FinalText,
			ToolFailures: turn.ToolFailures,
		}
		view.Runs = append(view.Runs, run)
	}
	for i := range view.Runs {
		run := &view.Runs[i]
		if record, ok := byTurn[run.TurnID]; ok {
			run.State, run.NativeSessionID = record.State, record.NativeSessionID
			run.EvidencePath, run.EvidenceSHA256 = record.LogPath, record.LogSHA256
			if record.EndedAt != nil {
				run.EndedAt = record.EndedAt.Format(time.RFC3339Nano)
			}
		}
		if records := usage[run.TurnID]; records != nil {
			run.Usage = records
		}
	}
}

func usageView(u observabilityapi.TurnUsageSummary) workflowapi.Usage {
	out := workflowapi.Usage{
		Model:         u.Model,
		UncachedInput: u.UncachedInput,
		Reasoning:     u.Reasoning,
		CostKind:      u.CostKind,
		CacheRead:     u.CacheRead,
		CacheWrite:    u.CacheWrite,
		Output:        u.Output,
		CostUSD:       u.CostUSD,
		PeakContext:   u.PeakContext,
		Partial:       u.Coverage == observability.UsageCoveragePartial,
	}
	if u.UncachedInput == nil || u.CacheRead == nil || (u.Provider != string(agent.Codex) && u.CacheWrite == nil) {
		return out
	}
	total := *u.UncachedInput
	if u.CacheRead != nil {
		total += *u.CacheRead
	}
	if u.CacheWrite != nil {
		total += *u.CacheWrite
	}
	out.InputTokens = &total
	return out
}

// cloneLocked returns a copy that shares no memory with the execution.
func (s *Service) cloneLocked(e *execution) workflowapi.Execution {
	view := e.view
	view.Active = e.running
	view.PendingComments = e.pendingCount()
	view.EscalatedAttempts = slices.Clone(view.EscalatedAttempts)
	view.Repositories = slices.Clone(view.Repositories)
	for i := range view.Repositories {
		view.Repositories[i].Files = slices.Clone(view.Repositories[i].Files)
	}
	view.Runs = slices.Clone(view.Runs)
	for i := range view.Runs {
		if n := view.Runs[i].Context.NativeRequests; n != nil {
			value := *n
			view.Runs[i].Context.NativeRequests = &value
		}
		view.Runs[i].Usage = slices.Clone(view.Runs[i].Usage)
		for j := range view.Runs[i].Usage {
			usage := &view.Runs[i].Usage[j]
			usage.InputTokens = cloneInt64(usage.InputTokens)
			usage.CacheRead = cloneInt64(usage.CacheRead)
			usage.CacheWrite = cloneInt64(usage.CacheWrite)
			usage.UncachedInput = cloneInt64(usage.UncachedInput)
			usage.Reasoning = cloneInt64(usage.Reasoning)
			usage.Output = cloneInt64(usage.Output)
			usage.CostUSD = cloneFloat64(usage.CostUSD)
			usage.PeakContext = cloneInt64(usage.PeakContext)
		}
	}
	view.Commands = slices.Clone(view.Commands)
	for i := range view.Commands {
		view.Commands[i].ExitCode = cloneInt(view.Commands[i].ExitCode)
	}
	view.Activity = slices.Clone(view.Activity)
	view.Messages = slices.Clone(view.Messages)
	view.Reviews = slices.Clone(view.Reviews)
	return view
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneFloat64(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func ref(p teamapi.Profile, duty runtimemodel.Duty) workflowapi.AgentRef {
	return workflowapi.AgentRef{
		ID:       p.ID,
		Name:     p.Name,
		Username: p.Username,
		Role:     p.Role,
		Harness:  p.Harness,
		Model:    p.Model,
		Duty:     duty,
	}
}
