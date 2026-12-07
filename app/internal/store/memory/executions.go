package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type executionRecord struct {
	checkpoint store.ExecutionCheckpoint
	attempts   map[int]string
}

type executionRun struct {
	uid     string
	attempt int
	launch  []byte
}

type eventKey struct {
	turn     string
	sequence int
}

// Executions shares the board lock so checkpoint and issue transitions are atomic.
type Executions struct {
	*Agents
	checkpoints    map[string]executionRecord
	executionOrder []string
	runs           map[string]executionRun
	requests       map[string]string // request ID to the execution that used it
	events         []store.ExecutionEvent
	eventIndex     map[eventKey]store.ExecutionEvent
	// origins records, once per message, the issue conversation and attempt it
	// was written in; a message outside issue conversations has none.
	origins map[int64]messageOrigin
	// deliveries holds each message's delivery state per recipient.
	deliveries map[int64]map[string]store.MessageDelivery
}

type messageOrigin struct {
	issueUID string
	attempt  int
}

func NewExecutions() *Executions {
	return &Executions{
		Agents:      NewAgents(),
		checkpoints: make(map[string]executionRecord),
		runs:        make(map[string]executionRun),
		requests:    make(map[string]string),
		eventIndex:  make(map[eventKey]store.ExecutionEvent),
		origins:     make(map[int64]messageOrigin),
		deliveries:  make(map[int64]map[string]store.MessageDelivery),
	}
}

func (s *Executions) LoadExecutions(ctx context.Context) ([]store.ExecutionCheckpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var result []store.ExecutionCheckpoint
	for _, id := range s.executionOrder {
		cp := s.checkpoints[id].checkpoint
		cp.Data = slices.Clone(cp.Data)
		result = append(result, cp)
	}
	return result, nil
}

// CompleteIssueManually moves a Todo or In Progress issue whose execution
// failed to Done and records the reason, leaving the execution unchanged.
func (s *Executions) CompleteIssueManually(ctx context.Context, uid string, revision int64, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	issue, ok := s.records[uid]
	if !ok {
		return store.ErrMissing
	}
	failed := false
	for _, record := range s.checkpoints {
		failed = failed || record.checkpoint.IssueUID == uid && record.checkpoint.Phase == "FAILED"
	}
	if issue.Revision != revision || !failed || (issue.Status != working.Todo && issue.Status != working.InProgress) {
		return store.ErrStale
	}
	issue.Status = working.Done
	issue.Revision++
	issue.Completions = append(slices.Clone(issue.Completions), working.ManualCompletion{
		Reason: reason,
		At:     time.Now().UTC().Format(time.RFC3339Nano),
	})
	s.records[uid] = issue
	return nil
}

func (s *Executions) ExecutionRunAttempts(ctx context.Context, uid string) (map[string]int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := map[string]int{}
	for turnID, run := range s.runs {
		if run.uid == uid {
			result[turnID] = run.attempt
		}
	}
	return result, nil
}

func (s *Executions) SaveExecution(ctx context.Context, cp store.ExecutionCheckpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	current, exists := s.checkpoints[cp.UID]
	if current.checkpoint.Version != cp.Version {
		return store.ErrStale
	}
	if exists {
		cp.IssueUID = current.checkpoint.IssueUID
	}
	issue, ok := s.records[cp.IssueUID]
	if !ok {
		return store.ErrStale
	}
	for id, record := range s.checkpoints {
		if id != cp.UID && (record.checkpoint.IssueUID == cp.IssueUID ||
			(cp.ObjectiveID != "" && record.checkpoint.ObjectiveID == cp.ObjectiveID)) {
			return store.ErrStale
		}
	}
	if cp.Attempt < 1 || !json.Valid(cp.Data) || !validPhase(cp.Phase) {
		return fmt.Errorf("invalid execution checkpoint")
	}
	attemptStatus, next := executionStatuses(cp.Phase, issue.Status)
	if !issue.Status.Allows(next) {
		return store.ErrStale
	}
	if _, recorded := current.attempts[cp.Attempt]; !recorded && cp.RequestID != "" {
		if _, used := s.requests[cp.RequestID]; used {
			return fmt.Errorf("execution request %q already began another attempt", cp.RequestID)
		}
		s.requests[cp.RequestID] = cp.UID
	}
	attempts := maps.Clone(current.attempts)
	if attempts == nil {
		attempts = make(map[int]string)
	}
	attempts[cp.Attempt] = attemptStatus
	cp.Attempt = max(cp.Attempt, current.checkpoint.Attempt)
	cp.Version++
	cp.Data = slices.Clone(cp.Data)
	if issue.Status != next {
		issue.Status = next
		issue.Revision++
	}
	if !exists {
		s.executionOrder = append(s.executionOrder, cp.UID)
	}
	s.checkpoints[cp.UID] = executionRecord{checkpoint: cp, attempts: attempts}
	s.records[issue.ID] = issue
	return nil
}

func validPhase(phase string) bool {
	return slices.Contains([]string{
		"PREPARING", "IMPLEMENTING", "REVIEWING", "REVISING", "RESPONDING",
		"STOPPING", "ACCEPTING", "IN_REVIEW", "ACCEPTED", "STOPPED", "INTERRUPTED", "FAILED",
	}, phase)
}

func executionStatuses(phase string, current working.Status) (string, working.Status) {
	switch phase {
	case "ACCEPTED":
		return phase, working.Done
	case "IN_REVIEW":
		return phase, working.InReview
	case "ACCEPTING":
		return "IN_REVIEW", current
	case "FAILED", "STOPPED", "INTERRUPTED":
		if current == working.InReview {
			return phase, working.InProgress
		}
		return phase, current
	default:
		return "IN_PROGRESS", working.InProgress
	}
}

func (s *Executions) LinkExecutionRun(ctx context.Context, uid string, attempt int, turnID string, launch []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	record := s.checkpoints[uid]
	if record.attempts[attempt] != "IN_PROGRESS" ||
		!slices.Contains([]string{"IMPLEMENTING", "REVIEWING", "REVISING", "RESPONDING"}, record.checkpoint.Phase) {
		return store.ErrTurnRunning
	}
	if _, exists := s.runs[turnID]; exists {
		return store.ErrStale
	}
	if !json.Valid(launch) {
		return fmt.Errorf("invalid execution launch")
	}
	s.runs[turnID] = executionRun{uid: uid, attempt: attempt, launch: slices.Clone(launch)}
	return nil
}

func (s *Executions) WriteExecutionEvents(ctx context.Context, events []store.ExecutionEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	pending := make(map[eventKey]store.ExecutionEvent)
	var ordered []store.ExecutionEvent
	for _, event := range events {
		if _, ok := s.runs[event.TurnID]; !ok {
			return store.ErrMissing
		}
		if event.Sequence < 1 || !json.Valid([]byte(event.Payload)) {
			return fmt.Errorf("invalid execution event")
		}
		key := eventKey{turn: event.TurnID, sequence: event.Sequence}
		existing, ok := s.eventIndex[key]
		if !ok {
			existing, ok = pending[key]
		}
		if ok {
			if existing.Kind != event.Kind || existing.Payload != event.Payload {
				return store.ErrStale
			}
			continue
		}
		pending[key] = event
		ordered = append(ordered, event)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	maps.Copy(s.eventIndex, pending)
	s.events = append(s.events, ordered...)
	return nil
}

func (s *Executions) RecentExecutionEvents(ctx context.Context, uid string, limit int) ([]store.ExecutionEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var result []store.ExecutionEvent
	for i := len(s.events) - 1; i >= 0 && (limit < 0 || len(result) < limit); i-- {
		event := s.events[i]
		if s.runs[event.TurnID].uid == uid {
			result = append(result, event)
		}
	}
	slices.Reverse(result)
	return result, nil
}
