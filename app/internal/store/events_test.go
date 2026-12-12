package store

import (
	"context"
	"errors"
	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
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
	writer, err := StartEventWriter(ctx, cfg, func(_ context.Context, batch []wfmodel.ExecutionEvent) error {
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
		if err := writer.Enqueue(ctx, wfmodel.ExecutionEvent{Sequence: seq}); err != nil {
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
	if err := writer.Enqueue(ctx, wfmodel.ExecutionEvent{Sequence: 4}); err != nil {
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
	writer, err := StartEventWriter(ctx, cfg, func(ctx context.Context, _ []wfmodel.ExecutionEvent) error {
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
	if err := writer.Enqueue(ctx, wfmodel.ExecutionEvent{Sequence: 1}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("timer never flushed below threshold")
	}
	for i := 2; i < 4; i++ {
		if err := writer.Enqueue(ctx, wfmodel.ExecutionEvent{Sequence: i}); err != nil {
			t.Fatal(err)
		}
	}
	blocked, stop := context.WithTimeout(ctx, 20*time.Millisecond)
	defer stop()
	if err := writer.Enqueue(blocked, wfmodel.ExecutionEvent{Sequence: 4}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("saturated enqueue = %v", err)
	}
}
