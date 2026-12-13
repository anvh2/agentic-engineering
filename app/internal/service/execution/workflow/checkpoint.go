package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	store "github.com/anvh2/agentic-engineering/app/internal/store"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

const checkpointTimeout = 10 * time.Second

type participantCheckpoint struct {
	Profile teamapi.Profile `json:"profile"`
	Model   string          `json:"model"`
	ID      string          `json:"id"`
}

type queuedComment struct {
	ID       string   `json:"id"`
	Body     string   `json:"body"`
	AgentIDs []string `json:"agentIds,omitempty"`
	Attempt  int      `json:"attempt,omitempty"`
	Typed    bool     `json:"typed,omitempty"`
	Carried  bool     `json:"carried,omitempty"`
}

type pendingMessage struct {
	Seq  int64  `json:"seq,omitempty"`
	Body string `json:"body"`
}

func (m *pendingMessage) UnmarshalJSON(data []byte) error {
	var body string
	if json.Unmarshal(data, &body) == nil {
		*m = pendingMessage{Body: body}
		return nil
	}
	type plain pendingMessage
	return json.Unmarshal(data, (*plain)(m))
}

type commentReceipt struct {
	Digest     string   `json:"digest"`
	Delivery   string   `json:"delivery"`
	Recipients []string `json:"recipients"`
}

type CheckpointDocument struct {
	View            workflowapi.Execution                  `json:"view"`
	Request         workflowapi.StartRequest               `json:"request"`
	Assignee        participantCheckpoint                  `json:"assignee"`
	Reviewer        participantCheckpoint                  `json:"reviewer"`
	Checkouts       []workspace.Checkout                   `json:"checkouts"`
	Prepared        bool                                   `json:"prepared"`
	Submitted       bool                                   `json:"submitted"`
	Verdict         collmodel.Verdict                      `json:"verdict"`
	Trees           []string                               `json:"trees"`
	Pending         map[runtimemodel.Duty][]pendingMessage `json:"pending"`
	Queued          []queuedComment                        `json:"queued"`
	CommentsSeen    map[string]bool                        `json:"commentsSeen"`
	Receipts        map[string]commentReceipt              `json:"receipts,omitempty"`
	ProjectSnapshot *projectapi.Project                    `json:"projectSnapshot,omitempty"`
	RequestID       string                                 `json:"requestId,omitempty"`
	Requests        map[string]bool                        `json:"requests,omitempty"`
	History         []string                               `json:"history,omitempty"`
	PriorRuns       int                                    `json:"priorRuns,omitempty"`
	Rejection       *rejection                             `json:"rejection,omitempty"`
	Summarized      string                                 `json:"summarized,omitempty"`
}

func (s *Service) persistLocked(e *execution) error {
	e.view.UpdatedAt = now()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), checkpointTimeout)
	defer cancel()
	data, err := e.checkpoint()
	if err == nil {
		record := store.ExecutionCheckpoint{
			UID:         e.uid,
			IssueUID:    e.view.IssueID,
			ObjectiveID: e.view.ObjectiveID,
			Phase:       string(e.view.Phase),
			Attempt:     e.view.Attempt,
			RequestID:   e.requestID,
			Version:     e.version,
			Data:        data,
		}
		if e.snapshotsUnsaved {
			record.ContextSnapshots, err = json.Marshal(e.contextSnapshots)
		}
		if err == nil {
			err = s.durable.SaveExecution(ctx, record)
		}
	}
	if err != nil {
		s.log.Error(err, "commit execution checkpoint", "issue_id", e.view.IssueID)
		e.abortLocked(err)
		return erp.IssueExecutionFailed
	}
	e.version++
	e.persistErr = nil
	e.unsaved, e.snapshotsUnsaved = false, false
	s.notify(e.view.IssueID)
	return nil
}

func (s *Service) persistChangedLocked(e *execution) error {
	if e.persistErr == nil && !e.unsaved {
		return nil
	}
	return s.persistLocked(e)
}

func (e *execution) checkpoint() ([]byte, error) {
	view := e.view
	view.Repositories = slices.Clone(view.Repositories)
	for i := range view.Repositories {
		view.Repositories[i].Patch = ""
	}
	document := CheckpointDocument{
		View:            view,
		Request:         e.request,
		Assignee:        e.assignee.checkpoint(),
		Reviewer:        e.reviewer.checkpoint(),
		Checkouts:       e.checkouts,
		Prepared:        e.prepared,
		Submitted:       e.submitted,
		Verdict:         e.verdict,
		Trees:           e.trees,
		Pending:         e.pending,
		Queued:          e.queued,
		CommentsSeen:    e.commentsSeen,
		Receipts:        e.receipts,
		ProjectSnapshot: e.projectSnapshot,
		RequestID:       e.requestID,
		Requests:        e.requests,
		History:         e.history,
		PriorRuns:       e.priorRuns,
		Rejection:       e.rejection,
		Summarized:      e.summarized,
	}
	return json.Marshal(document)
}

func (p participant) checkpoint() participantCheckpoint {
	return participantCheckpoint{
		Profile: p.profile,
		Model:   p.model,
		ID:      p.id,
	}
}

func (s *Service) restoreExecutions(ctx context.Context) error {
	records, err := s.durable.LoadExecutions(ctx)
	if err != nil {
		return fmt.Errorf("load execution history: %w", err)
	}
	for _, record := range records {
		e, err := s.restoreExecution(ctx, record)
		if errors.Is(err, errUnreadable) {
			if err := s.quarantine(ctx, record, err); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		s.executions[e.view.IssueID] = e
	}
	return nil
}

func (s *Service) restoreExecution(ctx context.Context, record store.ExecutionCheckpoint) (*execution, error) {
	var cp CheckpointDocument
	if err := json.Unmarshal(record.Data, &cp); err != nil {
		return nil, fmt.Errorf("%w: decode checkpoint: %w", errUnreadable, err)
	}
	if cp.View.IssueID != record.IssueUID || cp.View.Attempt != record.Attempt || cp.View.Phase != workflowapi.Phase(record.Phase) ||
		cp.View.ObjectiveID != record.ObjectiveID || cp.Request.IssueID != record.IssueUID {
		return nil, fmt.Errorf("%w: the checkpoint does not match its durable identity or phase", errUnreadable)
	}
	e := &execution{
		uid:             record.UID,
		version:         record.Version,
		view:            cp.View,
		request:         cp.Request,
		assignee:        restoreParticipant(cp.Assignee, runtimemodel.DutyAssignee),
		reviewer:        restoreParticipant(cp.Reviewer, runtimemodel.DutyReviewer),
		checkouts:       cp.Checkouts,
		prepared:        cp.Prepared,
		submitted:       cp.Submitted,
		verdict:         cp.Verdict,
		trees:           cp.Trees,
		pending:         cp.Pending,
		queued:          cp.Queued,
		commentsSeen:    cp.CommentsSeen,
		receipts:        cp.Receipts,
		projectSnapshot: cp.ProjectSnapshot,
		requestID:       cp.RequestID,
		requests:        cp.Requests,
		history:         cp.History,
		priorRuns:       cp.PriorRuns,
		rejection:       cp.Rejection,
		summarized:      cp.Summarized,
	}
	if len(record.ContextSnapshots) > 0 {
		if err := json.Unmarshal(record.ContextSnapshots, &e.contextSnapshots); err != nil {
			return nil, fmt.Errorf("%w: decode context snapshots: %w", errUnreadable, err)
		}
	}
	attempts, err := s.durable.ExecutionRunAttempts(ctx, e.uid)
	if err != nil {
		return nil, fmt.Errorf("load attempt provenance for %s: %w", e.uid, err)
	}
	attributeLegacyRuns(&e.view, attempts)
	if e.requests == nil {
		e.requests = map[string]bool{}
	}
	if e.pending == nil {
		e.pending = map[runtimemodel.Duty][]pendingMessage{}
	}
	if e.commentsSeen == nil {
		e.commentsSeen = map[string]bool{}
	}
	if e.receipts == nil {
		e.receipts = map[string]commentReceipt{}
	}
	if err := s.restoreObservations(ctx, e); err != nil {
		return nil, err
	}
	if err := s.reconcile(ctx, e); err != nil {
		return nil, err
	}
	if err := s.reconcileLostTurns(ctx, e); err != nil {
		return nil, err
	}
	settleErr := s.reconcileSettlement(ctx, e)
	if settleErr != nil || e.view.SettlementPending {
		e.view.SettlementPending = settleErr != nil
		if err := s.persistLocked(e); err != nil {
			return nil, err
		}
	}
	return e, nil
}

func (s *Service) restoreObservations(ctx context.Context, e *execution) error {
	events, err := s.durable.RecentExecutionEvents(ctx, e.uid, maxActivity)
	if err != nil {
		return err
	}
	duties := make(map[string]runtimemodel.Duty, len(e.view.Runs))
	for _, run := range e.view.Runs {
		duties[run.TurnID] = run.Duty
	}
	for _, event := range events {
		duty, exists := duties[event.TurnID]
		if !exists {
			continue
		}
		var observations []agent.Observation
		if err := json.Unmarshal([]byte(event.Payload), &observations); err != nil {
			return fmt.Errorf("%w: decode stored run event: %w", errUnreadable, err)
		}
		p := &e.assignee
		if duty == runtimemodel.DutyReviewer {
			p = &e.reviewer
		}
		s.appendObservations(e, p, event.TurnID, event.Sequence, event.OccurredAt, observations)
	}
	return nil
}

func restoreParticipant(cp participantCheckpoint, duty runtimemodel.Duty) participant {
	return participant{
		profile: cp.Profile,
		model:   cp.Model,
		duty:    duty,
		id:      cp.ID,
	}
}

func (s *Service) reconcile(ctx context.Context, e *execution) error {
	if e.view.Phase == workflowapi.PhaseAccepting {
		status, err := s.runtime.ObjectiveStatus(ctx, e.view.ObjectiveID)
		if err != nil {
			return err
		}
		if status == runtimeapi.ObjectiveDone {
			e.transition(workflowapi.PhaseAccepted, "Recovered the Director's recorded acceptance")
			e.view.AcceptedAt = now()
		} else {
			e.transition(workflowapi.PhaseInReview, "Waiting for the Director")
		}
		return s.persistLocked(e)
	}
	if !canTransition(e.view.Phase, workflowapi.PhaseInterrupted) {
		return nil
	}
	e.view.Cause = ""
	e.transition(workflowapi.PhaseInterrupted, "Application stopped during execution")
	e.view.ApprovedReview = ""
	e.verdict = ""
	s.recordLocked(e, "lifecycle", "Runtime", "Recovered interrupted execution. Recent native activity may require reconciliation.")
	return s.persistLocked(e)
}

func cloneAttempt(e *execution) *execution {
	out := *e
	out.trace, out.runSpan, out.span, out.turnSeq = nil, nil, nil, 0
	out.view.Activity = slices.Clone(e.view.Activity)
	out.view.EscalatedAttempts = slices.Clone(e.view.EscalatedAttempts)
	out.pending = maps.Clone(e.pending)
	out.commentsSeen = maps.Clone(e.commentsSeen)
	out.receipts = maps.Clone(e.receipts)
	out.requests = maps.Clone(e.requests)
	return &out
}

func (s *Service) recoverClaudeUsage(ctx context.Context, turns []runtimeapi.TurnSummary) {
	for _, turn := range turns {
		if turn.Agent != string(agent.Claude) || turn.State != "INTERRUPTED" || len(turn.Usage) != 0 || turn.NativeSessionID == "" {
			continue
		}
		var next time.Time
		for _, other := range turns {
			if other.NativeSessionID == turn.NativeSessionID && other.StartedAt.After(turn.StartedAt) && (next.IsZero() || other.StartedAt.Before(next)) {
				next = other.StartedAt
			}
		}
		usage := agent.InterruptedClaudeUsage(agent.ClaudeHomes(), turn.NativeSessionID, turn.StartedAt, next)
		if len(usage) == 0 {
			continue
		}
		if err := s.runtime.RecordLostTurnUsage(ctx, turn.TurnID, usage); err != nil {
			s.log.Error(err, "Store.RecordLostTurnUsage", "turn", turn.TurnID)
		}
	}
}

func (s *Service) reconcileLostTurns(ctx context.Context, e *execution) error {
	var lost []int
	claude := false
	for i, run := range e.view.Runs {
		if run.Harness == string(teammodel.HarnessCodex) && run.CommandTelemetry == "" {
			lost = append(lost, i)
		}
		claude = claude || run.Harness == string(teammodel.HarnessClaude) && len(run.Usage) == 0
	}
	if len(lost) == 0 && !claude {
		return nil
	}
	turns, err := s.runtime.ListTurns(ctx, e.view.ObjectiveID, maxRecoveredTurns)
	if err != nil {
		s.log.Error(err, "Store.ListTurns", "issue", e.view.IssueKey)
		return nil
	}
	records := make(map[string]runtimeapi.TurnSummary, len(turns))
	for _, turn := range turns {
		records[turn.TurnID] = turn
	}
	if claude {
		s.recoverClaudeUsage(ctx, turns)
	}
	changed := false
	for _, i := range lost {
		run := &e.view.Runs[i]
		record, ok := records[run.TurnID]
		if !ok || record.State != "INTERRUPTED" || record.NativeSessionID == "" {
			continue
		}
		p := &e.assignee
		if run.Duty == runtimemodel.DutyReviewer {
			p = &e.reviewer
		}
		var streamed []string
		for _, command := range e.view.Commands {
			if command.TurnID == run.TurnID && command.Source == "" {
				streamed = append(streamed, command.Command)
			}
		}
		result := agent.ReconcileInterruptedTurn(agent.CodexHomes(""), record.NativeSessionID, record.StartedAt, streamed)
		observations := make([]agent.Observation, 0, len(result.Missing))
		for _, command := range result.Missing {
			observations = append(observations, command.Observation())
		}
		at := run.EndedAt
		if at == "" {
			at = record.StartedAt.Format(time.RFC3339Nano)
		}
		s.appendObservations(e, p, run.TurnID, run.Events+1, at, observations)
		if result.Usage != nil && len(record.Usage) == 0 {
			if err := s.runtime.RecordLostTurnUsage(ctx, run.TurnID, []agent.Usage{*result.Usage}); err != nil {
				s.log.Error(err, "Store.RecordLostTurnUsage", "issue", e.view.IssueKey, "turn", run.TurnID)
			}
		}
		run.CommandTelemetry, run.CommandTelemetryReason, run.CommandsReconciled = result.State, result.Reason, len(result.Missing)
		report := runtimeapi.TurnReport{
			CommandTelemetry:       result.State,
			CommandTelemetryReason: result.Reason,
			CommandsReconciled:     len(result.Missing),
		}
		if note := commandTelemetryNote(p.profile.Name, report); note != "" {
			s.recordLocked(e, "telemetry", "Runtime", note)
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return s.persistLocked(e)
}

const maxRecoveredTurns = 200

func (e *execution) abortLocked(err error) {
	e.persistErr = err
	if e.running {
		e.setCauseLocked(workflowapi.CauseCheckpoint)
	}
	if e.cancel != nil {
		e.cancel()
	}
}
