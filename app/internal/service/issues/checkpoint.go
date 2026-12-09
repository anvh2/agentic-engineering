package issues

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const checkpointTimeout = 10 * time.Second

type participantCheckpoint struct {
	Profile   team.Profile         `json:"profile"`
	Model     string               `json:"model"`
	ID        string               `json:"id"`
	Checkouts []workspace.Checkout `json:"checkouts"`
}

type queuedComment struct {
	ID       string   `json:"id"`
	Body     string   `json:"body"`
	AgentIDs []string `json:"agentIds,omitempty"`
	// Attempt is the attempt that was current when the Director wrote the
	// comment; zero for a comment checkpointed before attempts were recorded.
	Attempt int  `json:"attempt,omitempty"`
	Typed   bool `json:"typed,omitempty"`
	// Carried marks a comment written before a fresh start. The new sessions
	// still receive it, but with its provenance: it may refer to work (a
	// report, findings) that exists only in a worktree the fresh start left.
	Carried bool `json:"carried,omitempty"`
}

// pendingMessage is a Director message waiting for a participant's next turn.
// Seq names its durable message so the turn that carries it can record the
// delivery; it is zero for a message checkpointed before deliveries existed.
type pendingMessage struct {
	Seq  int64  `json:"seq,omitempty"`
	Body string `json:"body"`
}

// UnmarshalJSON reads both the current form and the bare string older
// checkpoints stored.
func (m *pendingMessage) UnmarshalJSON(data []byte) error {
	var body string
	if json.Unmarshal(data, &body) == nil {
		*m = pendingMessage{Body: body}
		return nil
	}
	type plain pendingMessage
	return json.Unmarshal(data, (*plain)(m))
}

// commentReceipt is what a Director request produced. A repeat of the request
// returns it; the same request ID for a different message is rejected.
type commentReceipt struct {
	Digest     string   `json:"digest"`
	Delivery   string   `json:"delivery"`
	Recipients []string `json:"recipients"`
}

// ExecutionCheckpoint is the JSON stored in store.ExecutionCheckpoint.Data and
// restored by New. It is exported so recovery tests can seed a stored execution.
type ExecutionCheckpoint struct {
	View              Execution                             `json:"view"`
	Request           StartRequest                          `json:"request"`
	Assignee          participantCheckpoint                 `json:"assignee"`
	Reviewer          participantCheckpoint                 `json:"reviewer"`
	Prepared          bool                                  `json:"prepared"`
	SubmittedRevision int64                                 `json:"submittedRevision"`
	Submitted         bool                                  `json:"submitted"`
	Verdict           core.Verdict                          `json:"verdict"`
	Trees             []string                              `json:"trees"`
	Pending           map[core.Duty][]pendingMessage        `json:"pending"`
	Queued            []queuedComment                       `json:"queued"`
	CommentsSeen      map[string]bool                       `json:"commentsSeen"`
	Receipts          map[string]commentReceipt             `json:"receipts,omitempty"`
	ProjectSnapshot   *working.Project                      `json:"projectSnapshot,omitempty"`
	ContextSnapshots  map[core.Duty]ExecutionContextPreview `json:"contextSnapshots,omitempty"`
	RequestID         string                                `json:"requestId,omitempty"`
	Requests          map[string]bool                       `json:"requests,omitempty"`
	History           []string                              `json:"history,omitempty"`
	PriorRuns         int                                   `json:"priorRuns,omitempty"`
	Rejection         *rejection                            `json:"rejection,omitempty"`
	Summarized        string                                `json:"summarized,omitempty"`
}

func (s *Service) persistLocked(e *execution) error {
	e.view.UpdatedAt = now()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), checkpointTimeout)
	defer cancel()
	view := e.view
	view.Repositories = slices.Clone(view.Repositories)
	for i := range view.Repositories {
		view.Repositories[i].Patch = ""
	}
	checkpoint := ExecutionCheckpoint{
		View:              view,
		Request:           e.request,
		Assignee:          e.assignee.checkpoint(),
		Reviewer:          e.reviewer.checkpoint(),
		Prepared:          e.prepared,
		Submitted:         e.submitted,
		SubmittedRevision: e.submittedRevision,
		Verdict:           e.verdict,
		Trees:             e.trees,
		Pending:           e.pending,
		Queued:            e.queued,
		CommentsSeen:      e.commentsSeen,
		Receipts:          e.receipts,
		ProjectSnapshot:   e.projectSnapshot,
		ContextSnapshots:  e.contextSnapshots,
		RequestID:         e.requestID,
		Requests:          e.requests,
		History:           e.history,
		PriorRuns:         e.priorRuns,
		Rejection:         e.rejection,
		Summarized:        e.summarized,
	}
	data, err := json.Marshal(checkpoint)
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
		err = s.durable.SaveExecution(ctx, record)
	}
	if err != nil {
		s.log.Error(err, "commit execution checkpoint", "issue_id", e.view.IssueID)
		e.persistErr = err
		if e.cancel != nil {
			e.cancel()
		}
		return ErrExecutionFailed
	}
	e.version++
	e.persistErr = nil
	s.notify(e.view.IssueID)
	return nil
}

func (p participant) checkpoint() participantCheckpoint {
	return participantCheckpoint{
		Profile:   p.profile,
		Model:     p.model,
		ID:        p.id,
		Checkouts: p.checkouts,
	}
}

func (s *Service) restoreExecutions(ctx context.Context) error {
	records, err := s.durable.LoadExecutions(ctx)
	if err != nil {
		return fmt.Errorf("load execution history: %w", err)
	}
	for _, record := range records {
		var cp ExecutionCheckpoint
		if err := json.Unmarshal(record.Data, &cp); err != nil {
			return fmt.Errorf("decode checkpoint for %s: %w", record.UID, err)
		}
		if cp.View.IssueID != record.IssueUID || cp.View.Attempt != record.Attempt || cp.View.Phase != Phase(record.Phase) ||
			cp.View.ObjectiveID != record.ObjectiveID || cp.Request.IssueID != record.IssueUID {
			return errors.New("execution checkpoint does not match durable identity or phase")
		}
		e := &execution{
			uid:               record.UID,
			version:           record.Version,
			view:              cp.View,
			request:           cp.Request,
			assignee:          restoreParticipant(cp.Assignee, core.DutyAssignee),
			reviewer:          restoreParticipant(cp.Reviewer, core.DutyReviewer),
			prepared:          cp.Prepared,
			submitted:         cp.Submitted,
			submittedRevision: cp.SubmittedRevision,
			verdict:           cp.Verdict,
			trees:             cp.Trees,
			pending:           cp.Pending,
			queued:            cp.Queued,
			commentsSeen:      cp.CommentsSeen,
			receipts:          cp.Receipts,
			projectSnapshot:   cp.ProjectSnapshot,
			contextSnapshots:  cp.ContextSnapshots,
			requestID:         cp.RequestID,
			requests:          cp.Requests,
			history:           cp.History,
			priorRuns:         cp.PriorRuns,
			rejection:         cp.Rejection,
			summarized:        cp.Summarized,
		}
		attempts, err := s.durable.ExecutionRunAttempts(ctx, e.uid)
		if err != nil {
			return fmt.Errorf("load attempt provenance for %s: %w", e.uid, err)
		}
		attributeLegacyRuns(&e.view, attempts)
		if e.requests == nil {
			e.requests = map[string]bool{}
		}
		if e.pending == nil {
			e.pending = map[core.Duty][]pendingMessage{}
		}
		if e.commentsSeen == nil {
			e.commentsSeen = map[string]bool{}
		}
		if e.receipts == nil {
			e.receipts = map[string]commentReceipt{}
		}
		if err := s.restoreObservations(ctx, e); err != nil {
			return err
		}
		if err := s.reconcile(ctx, e); err != nil {
			return err
		}
		// Reconcile accepted tasks even when the previous process stopped during
		// Accept. Keep a visible obligation if the store or cleanup is unavailable.
		settleErr := s.reconcileSettlement(ctx, e)
		if settleErr != nil || e.view.SettlementPending {
			e.view.SettlementPending = settleErr != nil
			if err := s.persistLocked(e); err != nil {
				return err
			}
		}
		s.executions[e.view.IssueID] = e
	}
	return nil
}

func (s *Service) restoreObservations(ctx context.Context, e *execution) error {
	events, err := s.durable.RecentExecutionEvents(ctx, e.uid, maxActivity)
	if err != nil {
		return err
	}
	duties := make(map[string]core.Duty, len(e.view.Runs))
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
			return fmt.Errorf("decode stored run event: %w", err)
		}
		p := &e.assignee
		if duty == core.DutyReviewer {
			p = &e.reviewer
		}
		s.appendObservations(e, p, event.TurnID, event.Sequence, event.At, observations)
	}
	return nil
}

func restoreParticipant(cp participantCheckpoint, duty core.Duty) participant {
	return participant{
		profile:   cp.Profile,
		model:     cp.Model,
		duty:      duty,
		id:        cp.ID,
		checkouts: cp.Checkouts,
	}
}

func (s *Service) reconcile(ctx context.Context, e *execution) error {
	if e.view.Phase == PhaseAccepting {
		tasks, err := s.store.ListTasks(ctx, e.view.ObjectiveID)
		if err != nil {
			return err
		}
		if len(tasks) == 1 && tasks[0].Status == core.TaskAccepted {
			e.transition(PhaseAccepted, "Recovered the Director's recorded acceptance")
			e.view.AcceptedAt = now()
		} else {
			e.transition(PhaseInReview, "Waiting for the Director")
		}
		return s.persistLocked(e)
	}
	if !e.view.Phase.canTransition(PhaseInterrupted) {
		return nil
	}
	e.transition(PhaseInterrupted, "Application stopped during execution")
	e.view.ApprovedReview = ""
	e.verdict = ""
	s.recordLocked(e, "lifecycle", "Runtime", "Recovered interrupted execution. Recent native activity may require reconciliation.")
	return s.persistLocked(e)
}

func cloneAttempt(e *execution) *execution {
	out := *e
	out.trace, out.runSpan, out.span, out.turnSeq = nil, nil, nil, 0 // a retry is a new trace
	out.view.Activity = slices.Clone(e.view.Activity)
	out.pending = maps.Clone(e.pending)
	out.commentsSeen = maps.Clone(e.commentsSeen)
	out.receipts = maps.Clone(e.receipts)
	out.requests = maps.Clone(e.requests)
	return &out
}
