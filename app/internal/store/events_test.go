package store

import (
	"context"
	"errors"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"sync"
	"testing"
	"time"
)

func TestEventWriterThresholdBarrierAndFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	failed := errors.New("fixture write failure")
	var (
		mu      sync.Mutex
		written []int
	)
	cfg := EventConfig{Size: 2, Capacity: 4, Interval: time.Hour, WriteTimeout: time.Second}
	writer, err := StartEventWriter(ctx, cfg, func(_ context.Context, batch []models.ExecutionEvent) error {
		mu.Lock()
		defer mu.Unlock()
		for _, event := range batch {
			if event.Sequence == 4 {
				return failed
			}
			written = append(written, event.Sequence)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := writer.Close(ctx); !errors.Is(err, failed) {
			t.Errorf("close error = %v", err)
		}
	}()
	for seq := 1; seq <= 3; seq++ {
		if err := writer.Enqueue(ctx, models.ExecutionEvent{Sequence: seq}); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	n := len(written)
	mu.Unlock()
	if n != 3 {
		t.Fatalf("flushed %d events, want 3", n)
	}
	if err := writer.Enqueue(ctx, models.ExecutionEvent{Sequence: 4}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Flush(ctx); !errors.Is(err, failed) {
		t.Fatalf("barrier error = %v", err)
	}
}

func TestEventWriterBackpressuresAndFlushesOnTimer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var (
		entered = make(chan struct{}, 3)
		release = make(chan struct{}, 3)
	)
	cfg := EventConfig{Size: 2, Capacity: 2, Interval: 15 * time.Millisecond, WriteTimeout: time.Second}
	writer, err := StartEventWriter(ctx, cfg, func(ctx context.Context, _ []models.ExecutionEvent) error {
		entered <- struct{}{}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		close(release)
		if err := writer.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	if err := writer.Enqueue(ctx, models.ExecutionEvent{Sequence: 1}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("timer never flushed below threshold")
	}
	for i := 2; i < 4; i++ {
		if err := writer.Enqueue(ctx, models.ExecutionEvent{Sequence: i}); err != nil {
			t.Fatal(err)
		}
	}
	blocked, stop := context.WithTimeout(ctx, 20*time.Millisecond)
	defer stop()
	if err := writer.Enqueue(blocked, models.ExecutionEvent{Sequence: 4}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("saturated enqueue = %v", err)
	}
}

// G1 / P-25: one transient write failure must not poison the application-wide
// event writer. Every running execution shares this writer
// (cmd/collaboration.go), so a sticky failure fails all of them until restart.
func TestEventWriterAcceptsLaterBatchesAfterATransientFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	transient := errors.New("fixture transient write failure")
	var (
		mu      sync.Mutex
		calls   int
		written []int
	)
	cfg := EventConfig{Size: 10, Capacity: 20, Interval: time.Hour, WriteTimeout: time.Second}
	writer, err := StartEventWriter(ctx, cfg, func(_ context.Context, batch []models.ExecutionEvent) error {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return transient
		}
		for _, event := range batch {
			written = append(written, event.Sequence)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close(ctx) }()

	// Execution A's batch hits the transient failure; its own flush may report it.
	if err := writer.Enqueue(ctx, models.ExecutionEvent{Sequence: 1}); err != nil {
		t.Fatal(err)
	}
	_ = writer.Flush(ctx)

	// Execution B's later events must still be accepted and written.
	if err := writer.Enqueue(ctx, models.ExecutionEvent{Sequence: 2}); err != nil {
		t.Fatalf("enqueue after a transient failure = %v, want the writer to recover", err)
	}
	if err := writer.Flush(ctx); err != nil {
		t.Fatalf("flush after a transient failure = %v, want the writer to recover", err)
	}
	mu.Lock()
	defer mu.Unlock()
	found := false
	for _, seq := range written {
		if seq == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("written = %v, want the later event 2 persisted", written)
	}
}

// A turn whose events are refused for good fails only that turn: events of
// another turn in the same batch are written, and its flush succeeds.
func TestEventWriterScopesAPermanentFailureToItsTurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	refused := errors.New("fixture refused turn")
	var (
		mu      sync.Mutex
		written []int64
	)
	cfg := EventConfig{Size: 10, Capacity: 20, Interval: time.Hour, WriteTimeout: time.Second}
	writer, err := StartEventWriter(ctx, cfg, func(_ context.Context, batch []models.ExecutionEvent) error {
		mu.Lock()
		defer mu.Unlock()
		for _, event := range batch {
			if event.TurnID == 1 {
				return refused
			}
		}
		for _, event := range batch {
			written = append(written, event.TurnID)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close(ctx) }()
	for _, turn := range []int64{1, 2, 1, 2} {
		if err := writer.Enqueue(ctx, models.ExecutionEvent{TurnID: turn}); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.FlushTurn(ctx, 2); err != nil {
		t.Fatalf("flush of the healthy turn = %v, want nil", err)
	}
	if err := writer.FlushTurn(ctx, 1); !errors.Is(err, refused) {
		t.Fatalf("flush of the refused turn = %v, want %v", err, refused)
	}
	if err := writer.Enqueue(ctx, models.ExecutionEvent{TurnID: 1}); !errors.Is(err, refused) {
		t.Fatalf("enqueue for the refused turn = %v, want %v", err, refused)
	}
	if err := writer.Enqueue(ctx, models.ExecutionEvent{TurnID: 3}); err != nil {
		t.Fatalf("enqueue for a new turn = %v, want nil", err)
	}
	if err := writer.FlushTurn(ctx, 3); err != nil {
		t.Fatalf("flush of a new turn = %v, want nil", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(written) != 3 || written[0] != 2 || written[1] != 2 || written[2] != 3 {
		t.Fatalf("written turns = %v, want [2 2 3]", written)
	}
}

// R2-4: while the database is busy every write waits out its timeout. One
// flush must not hold the single writer, and every turn waiting on it, for
// one more timeout per turn in the batch: all its attempts share one timeout.
func TestEventWriterBoundsAFlushWhileTheDatabaseIsBusy(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	const timeout = 100 * time.Millisecond
	var (
		mu    sync.Mutex
		calls int
	)
	cfg := EventConfig{Size: 20, Capacity: 40, Interval: time.Hour, WriteTimeout: timeout}
	writer, err := StartEventWriter(ctx, cfg, func(ctx context.Context, _ []models.ExecutionEvent) error {
		mu.Lock()
		calls++
		mu.Unlock()
		<-ctx.Done()
		return ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close(ctx) }()
	for turn := int64(1); turn <= 6; turn++ {
		if err := writer.Enqueue(ctx, models.ExecutionEvent{TurnID: turn}); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	if err := writer.FlushTurn(ctx, 3); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("flush during a busy database = %v, want a deadline failure", err)
	}
	if took := time.Since(start); took > timeout+150*time.Millisecond {
		t.Fatalf("one flush held the writer for %v, want about one write timeout (%v)", took, timeout)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatalf("writes = %d, want 1: the busy write used the whole budget, so no turn is tried on its own", calls)
	}
	for turn := int64(1); turn <= 6; turn++ {
		if writer.turnFailure(turn) == nil {
			t.Fatalf("turn %d is not failed although its events were not written", turn)
		}
	}
}

// A refusal that a retry cannot clear goes straight to the per-turn split.
func TestEventWriterDoesNotRetryARefusedBatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var (
		mu    sync.Mutex
		calls int
	)
	cfg := EventConfig{Size: 10, Capacity: 20, Interval: time.Hour, WriteTimeout: time.Second}
	writer, err := StartEventWriter(ctx, cfg, func(_ context.Context, batch []models.ExecutionEvent) error {
		mu.Lock()
		defer mu.Unlock()
		calls++
		for _, event := range batch {
			if event.TurnID == 1 {
				return ErrStale
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close(ctx) }()
	for _, turn := range []int64{1, 2} {
		if err := writer.Enqueue(ctx, models.ExecutionEvent{TurnID: turn}); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.FlushTurn(ctx, 2); err != nil {
		t.Fatalf("flush of the healthy turn = %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 3 {
		t.Fatalf("writes = %d, want 3 (the batch once, then each turn)", calls)
	}
}
