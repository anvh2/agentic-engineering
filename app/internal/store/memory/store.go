package memory

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	c "github.com/anvh2/agentic-engineering/app/internal/models/coordination"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// Store is the test composition root. All direct operations share one lock.
type Store struct{ *Turns }

var _ store.TransactionalCoordination = (*Store)(nil)
var _ store.Executions = (*Store)(nil)

func New() *Store { return &Store{Turns: NewTurns()} }

// Transaction stages coordination records on an isolated store. The parent
// remains locked until the callback succeeds, fails, or panics.
func (s *Store) Transaction(ctx context.Context, fn func(store.Coordination) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	tx := New()
	tx.projects = maps.Clone(s.projects)
	tx.profiles = maps.Clone(s.profiles)
	tx.coordProjects = maps.Clone(s.coordProjects)
	tx.objectives = maps.Clone(s.objectives)
	tx.participants = maps.Clone(s.participants)
	tx.messages = slices.Clone(s.messages)
	tx.tasks = maps.Clone(s.tasks)
	tx.taskCreated = maps.Clone(s.taskCreated)
	tx.reviews = slices.Clone(s.reviews)
	tx.sessions = maps.Clone(s.sessions)
	tx.turns = maps.Clone(s.turns)
	tx.turnOrder = slices.Clone(s.turnOrder)
	tx.tokens = maps.Clone(s.tokens)
	tx.usage = slices.Clone(s.usage)
	tx.snapshots = maps.Clone(s.snapshots)
	tx.checkpoints = maps.Clone(s.checkpoints)
	tx.runs = maps.Clone(s.runs)
	tx.origins = maps.Clone(s.origins)
	tx.deliveries = maps.Clone(s.deliveries)
	if err := fn(tx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.coordProjects, s.objectives, s.participants = tx.coordProjects, tx.objectives, tx.participants
	s.messages, s.tasks, s.taskCreated, s.reviews = tx.messages, tx.tasks, tx.taskCreated, tx.reviews
	s.sessions, s.turns, s.turnOrder, s.tokens = tx.sessions, tx.turns, tx.turnOrder, tx.tokens
	s.usage, s.snapshots, s.runs = tx.usage, tx.snapshots, tx.runs
	s.origins, s.deliveries = tx.origins, tx.deliveries
	return nil
}

// LinkExecutionRun checks native turn existence before binding an attempt.
func (s *Store) LinkExecutionRun(ctx context.Context, uid string, attempt int, turnID string, launch []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := s.turns[turnID]; !ok {
		return store.ErrMissing
	}
	record := s.checkpoints[uid]
	if record.attempts[attempt] != "IN_PROGRESS" || !slices.Contains([]string{"IMPLEMENTING", "REVIEWING", "REVISING", "RESPONDING"}, record.checkpoint.Phase) {
		return store.ErrTurnRunning
	}
	if _, ok := s.runs[turnID]; ok {
		return store.ErrStale
	}
	if !json.Valid(launch) {
		return store.ErrStale
	}
	s.runs[turnID] = executionRun{uid: uid, attempt: attempt, launch: slices.Clone(launch)}
	return nil
}

// Keep the coordination contract explicit at the composition boundary.
var _ c.Duty = c.DutyAssignee
