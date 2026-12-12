package store

import (
	"context"
	"errors"
	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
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
	event   wfmodel.ExecutionEvent
	barrier chan error
}

// EventWriter owns the bounded streaming queue. Enqueue applies backpressure.
// A terminal caller waits at a barrier before committing the run outcome.
type EventWriter struct {
	mu     sync.RWMutex
	closed bool
	queue  chan eventRequest
	done   chan struct{}
	failed chan struct{}
	result error // Published by closing failed or done.
}

func StartEventWriter(ctx context.Context, cfg EventConfig, write func(context.Context, []wfmodel.ExecutionEvent) error) (*EventWriter, error) {
	if cfg.Size < 1 || cfg.Capacity < cfg.Size || cfg.Interval <= 0 || cfg.WriteTimeout <= 0 || write == nil {
		return nil, errors.New("invalid event writer configuration")
	}
	w := &EventWriter{
		queue:  make(chan eventRequest, cfg.Capacity),
		done:   make(chan struct{}),
		failed: make(chan struct{}),
	}
	// The composition root drains this writer after cancelling the producers.
	go w.run(context.WithoutCancel(ctx), cfg, write)
	return w, nil
}

func (w *EventWriter) Enqueue(ctx context.Context, event wfmodel.ExecutionEvent) error {
	return w.submit(ctx, eventRequest{event: event})
}

func (w *EventWriter) Flush(ctx context.Context) error {
	barrier := make(chan error, 1)
	if err := w.submit(ctx, eventRequest{barrier: barrier}); err != nil {
		return err
	}
	select {
	case err := <-barrier:
		return err
	case <-ctx.Done():
		return ctx.Err()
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
	case <-w.failed:
		return w.result
	default:
	}
	select {
	case <-w.failed:
		return w.result
	case <-ctx.Done():
		return ctx.Err()
	case w.queue <- request:
		return nil
	}
}

func (w *EventWriter) run(ctx context.Context, cfg EventConfig, write func(context.Context, []wfmodel.ExecutionEvent) error) {
	defer close(w.done)
	// The timer runs only while an event waits, so an idle writer never wakes
	// up.
	timer := time.NewTimer(cfg.Interval)
	timer.Stop()
	defer timer.Stop()
	batch := make([]wfmodel.ExecutionEvent, 0, cfg.Size)
	flush := func() {
		timer.Stop()
		if len(batch) == 0 || w.result != nil {
			return
		}
		callCtx, cancel := context.WithTimeout(ctx, cfg.WriteTimeout)
		err := write(callCtx, batch)
		cancel()
		clear(batch)
		batch = batch[:0]
		if err != nil {
			w.result = err
			close(w.failed)
		}
	}
	for {
		select {
		case <-timer.C:
			flush()
		case item, open := <-w.queue:
			if !open {
				flush()
				return
			}
			if item.barrier != nil {
				flush()
				item.barrier <- w.result
			} else if w.result == nil {
				batch = append(batch, item.event)
				if len(batch) == cfg.Size {
					flush()
				} else if len(batch) == 1 {
					timer.Reset(cfg.Interval)
				}
			}
		}
	}
}
