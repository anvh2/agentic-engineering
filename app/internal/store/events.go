package store

import (
	"context"
	"errors"
	"fmt"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"sync"
	"time"
)

type EventConfig struct {
	Size         int
	Capacity     int
	Interval     time.Duration
	WriteTimeout time.Duration
}

func DefaultEventConfig() EventConfig {
	return EventConfig{
		Size:         100,
		Capacity:     4096,
		Interval:     250 * time.Millisecond,
		WriteTimeout: 10 * time.Second,
	}
}

type eventRequest struct {
	event   models.ExecutionEvent
	barrier chan error
	turn    *int64
}

// EventWriter batches execution events for every running execution. A write
// failure is scoped to the turns whose events could not be written: the writer
// retries the batch once, then writes each turn's events on their own, so one
// turn's refused events never fail another execution.
type EventWriter struct {
	mu     sync.RWMutex
	closed bool
	queue  chan eventRequest
	done   chan struct{}
	result error

	failedMu sync.Mutex
	failed   map[int64]error
}

func StartEventWriter(ctx context.Context, cfg EventConfig, write func(context.Context, []models.ExecutionEvent) error) (*EventWriter, error) {
	if cfg.Size < 1 || cfg.Capacity < cfg.Size || cfg.Interval <= 0 || cfg.WriteTimeout <= 0 || write == nil {
		return nil, errors.New("invalid event writer configuration")
	}
	w := &EventWriter{
		queue:  make(chan eventRequest, cfg.Capacity),
		done:   make(chan struct{}),
		failed: map[int64]error{},
	}
	go w.run(context.WithoutCancel(ctx), cfg, write)
	return w, nil
}

// Enqueue queues one event. It fails when an earlier event of the same turn
// could not be written.
func (w *EventWriter) Enqueue(ctx context.Context, event models.ExecutionEvent) error {
	if err := w.turnFailure(event.TurnID); err != nil {
		return err
	}
	return w.submit(ctx, eventRequest{event: event})
}

// Flush writes every queued event and returns the error of the write it
// triggered, if that write failed for any turn.
func (w *EventWriter) Flush(ctx context.Context) error {
	return w.barrier(ctx, nil)
}

// FlushTurn writes every queued event and reports only the given turn's
// failure, so another turn's refused events do not fail this turn.
func (w *EventWriter) FlushTurn(ctx context.Context, turnID int64) error {
	return w.barrier(ctx, &turnID)
}

func (w *EventWriter) barrier(ctx context.Context, turn *int64) error {
	barrier := make(chan error, 1)
	if err := w.submit(ctx, eventRequest{barrier: barrier, turn: turn}); err != nil {
		return err
	}
	select {
	case err := <-barrier:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *EventWriter) turnFailure(turnID int64) error {
	w.failedMu.Lock()
	defer w.failedMu.Unlock()
	return w.failed[turnID]
}

func (w *EventWriter) failTurn(turnID int64, err error) {
	w.failedMu.Lock()
	defer w.failedMu.Unlock()
	if _, ok := w.failed[turnID]; !ok {
		w.failed[turnID] = err
	}
}

func (w *EventWriter) Close(ctx context.Context) error {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		close(w.queue)
	}
	w.mu.Unlock()
	select {
	case <-w.done:
		return w.result
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *EventWriter) submit(ctx context.Context, request eventRequest) error {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return errors.New("event writer is closed")
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case w.queue <- request:
		return nil
	}
}

func (w *EventWriter) run(ctx context.Context, cfg EventConfig, write func(context.Context, []models.ExecutionEvent) error) {
	defer close(w.done)
	timer := time.NewTimer(cfg.Interval)
	timer.Stop()
	defer timer.Stop()
	batch := make([]models.ExecutionEvent, 0, cfg.Size)
	// flush writes the batch and returns the first failure. A failed batch is
	// retried once (writes are idempotent by turn and sequence) unless the
	// failure is a refusal that cannot clear, then written turn by turn so only
	// the turns that still fail are marked failed. All attempts of one flush
	// share a budget of one write timeout, so a busy database stalls the
	// single writer, and every turn waiting on it, for at most that long
	// rather than once more per turn in the batch. When the budget runs out,
	// every turn left in the batch is failed: its events could not be stored.
	flush := func() error {
		timer.Stop()
		if len(batch) == 0 {
			return nil
		}
		defer func() {
			clear(batch)
			batch = batch[:0]
		}()
		budget := time.Now().Add(cfg.WriteTimeout)
		attempt := func(events []models.ExecutionEvent) error {
			remaining := time.Until(budget)
			if remaining <= 0 {
				return errFlushBudget
			}
			callCtx, cancel := context.WithTimeout(ctx, remaining)
			defer cancel()
			return write(callCtx, events)
		}
		err := attempt(batch)
		if err == nil {
			return nil
		}
		if !refused(err) {
			if err = attempt(batch); err == nil {
				return nil
			}
		}
		var first error
		for _, group := range byTurn(batch) {
			if err := attempt(group); err != nil {
				w.failTurn(group[0].TurnID, err)
				if first == nil {
					first = err
				}
			}
		}
		if first != nil && w.result == nil {
			w.result = first
		}
		return first
	}
	for {
		select {
		case <-timer.C:
			_ = flush()
		case item, open := <-w.queue:
			if !open {
				_ = flush()
				return
			}
			if item.barrier != nil {
				err := flush()
				if item.turn != nil {
					err = w.turnFailure(*item.turn)
				}
				item.barrier <- err
				continue
			}
			if w.turnFailure(item.event.TurnID) != nil {
				continue
			}
			batch = append(batch, item.event)
			if len(batch) == cfg.Size {
				_ = flush()
			} else if len(batch) == 1 {
				timer.Reset(cfg.Interval)
			}
		}
	}
}

// errFlushBudget fails the turns a flush could not reach before its budget
// ran out. It names the timeout, not another turn's write error.
var errFlushBudget = fmt.Errorf("events were not written within the write timeout: %w", context.DeadlineExceeded)

// refused reports a write failure that a retry cannot clear: the events
// conflict with stored ones or their turn does not exist.
func refused(err error) bool {
	return errors.Is(err, ErrStale) || errors.Is(err, ErrMissing)
}

func byTurn(events []models.ExecutionEvent) [][]models.ExecutionEvent {
	index := map[int64]int{}
	var groups [][]models.ExecutionEvent
	for _, event := range events {
		i, ok := index[event.TurnID]
		if !ok {
			i = len(groups)
			index[event.TurnID] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], event)
	}
	return groups
}
