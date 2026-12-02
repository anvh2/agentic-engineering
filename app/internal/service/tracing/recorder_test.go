package tracing

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models/observability"
)

type fakeSink struct {
	mu      sync.Mutex
	batches []observability.Batch
	fail    func(observability.Batch) error
	block   chan struct{}
	calls   int
}

func (f *fakeSink) Ingest(_ context.Context, b observability.Batch) error {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fail != nil {
		if err := f.fail(b); err != nil {
			return err
		}
	}
	f.batches = append(f.batches, b)
	return nil
}

func (f *fakeSink) spans() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, b := range f.batches {
		n += len(b.Spans)
	}
	return n
}

func newRecorder(t *testing.T, sink Sink, cfg Config) *Recorder {
	t.Helper()
	r, err := New(sink, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(context.Background()) })
	return r
}

func info() AttemptInfo {
	return AttemptInfo{ProjectUID: "p", IssueUID: "i", ExecutionUID: "e", Attempt: 1, Name: "Run"}
}

func TestBatchesCoalesceInOrderAndFlushOnClose(t *testing.T) {
	sink := &fakeSink{}
	r := newRecorder(t, sink, Config{FlushInterval: time.Hour})
	a := r.Begin(info())
	child := a.Start(a.Root(), "PREPARE", "prepare", observability.SourceAeRuntime, "prepare", nil)
	child.End(observability.SpanStatusSucceeded, nil)
	a.Finish(observability.TraceStatusSucceeded)
	if err := r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if sink.calls != 1 {
		t.Fatalf("one trace must commit as one transaction, got %d", sink.calls)
	}
	b := sink.batches[0]
	if len(b.Spans) != 2 || b.Spans[0].ParentUID != "" || b.Spans[1].ParentUID != b.Spans[0].UID {
		t.Fatalf("parents must precede children: %+v", b.Spans)
	}
	if len(b.SpanOutcomes) != 2 || b.TraceOutcome == nil || b.TraceOutcome.Status != observability.TraceStatusSucceeded {
		t.Fatalf("outcomes missing: %+v", b)
	}
	if s := r.Stats(); s.Persisted != 5 || s.Dropped != 0 || s.Failed != 0 {
		t.Fatalf("stats: %+v", s)
	}
}

func TestFullQueueDropsWithoutBlockingAndCountsLoss(t *testing.T) {
	sink := &fakeSink{block: make(chan struct{})}
	r := newRecorder(t, sink, Config{QueueSize: 2, BatchRows: 1, FlushInterval: time.Hour})
	a := r.Begin(info())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 50; i++ {
			a.Start(a.Root(), "STEP", "step", observability.SourceAeRuntime, "", nil)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("StartSpan must never block on persistence")
	}
	if s := r.Stats(); s.Dropped == 0 {
		t.Fatalf("overflow must be observable: %+v", s)
	}
	close(sink.block)
}

func TestFailureIsIsolatedRetriedAndNeverPanics(t *testing.T) {
	poison := "span-poison"
	sink := &fakeSink{fail: func(b observability.Batch) error {
		for _, s := range b.Spans {
			if s.Name == poison {
				return errors.New("rejected")
			}
		}
		return nil
	}}
	r := newRecorder(t, sink, Config{Retries: 1, RetryBackoff: time.Millisecond, FlushInterval: time.Hour})
	a := r.Begin(info())
	a.Start(a.Root(), "STEP", poison, observability.SourceAeRuntime, "bad", nil)
	a.Start(a.Root(), "STEP", "good", observability.SourceAeRuntime, "good", nil)
	if err := r.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	s := r.Stats()
	if s.Failed != 1 || s.Retried == 0 || s.LastError == "" || sink.spans() != 2 {
		t.Fatalf("bad fragment must fail alone after bounded retry: %+v spans=%d", s, sink.spans())
	}
}

func TestClosedRecorderRejectsAndDisabledTracingIsSafe(t *testing.T) {
	r := newRecorder(t, &fakeSink{}, Config{})
	a := r.Begin(info())
	if err := r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r.Submit(observability.Batch{}) {
		t.Fatal("closed recorder must reject")
	}
	var none *Recorder
	var attempt = none.Begin(info())
	attempt.Start(nil, "X", "x", observability.SourceAeRuntime, "", nil).End(observability.SpanStatusFailed, nil)
	attempt.Finish(observability.TraceStatusFailed)
	a.Finish(observability.TraceStatusFailed) // after close: counted, no panic
	if none.Submit(observability.Batch{}) || attempt.TraceUID() != "" {
		t.Fatal("nil recorder must be inert")
	}
}

func TestIdentifiersAreStableAndReplaySafe(t *testing.T) {
	sink := &fakeSink{}
	r := newRecorder(t, sink, Config{FlushInterval: time.Hour})
	first, second := r.Begin(info()), r.Begin(info())
	if first.TraceUID() != second.TraceUID() || first.TraceID() != second.TraceID() || len(first.TraceID()) != 32 {
		t.Fatal("same execution attempt must map to the same trace")
	}
	other := info()
	other.Attempt = 2
	if r.Begin(other).TraceUID() == first.TraceUID() {
		t.Fatal("a retry needs its own trace")
	}
	a := first.Start(first.Root(), "AGENT", "turn", observability.SourceAeRuntime, "turn:t1", nil)
	b := second.Start(second.Root(), "AGENT", "turn", observability.SourceAeRuntime, "turn:t1", nil)
	if a.UID() != b.UID() {
		t.Fatal("explicit keys must give stable span IDs")
	}
	snap := first.Agent("agent-1", "Developer", "claude")
	first.Turn(a, snap, "t1", "implementing", observability.TurnStatusSucceeded, time.Now())
	first.Turn(a, snap, "t1", "implementing", observability.TurnStatusSucceeded, time.Now())
	_ = r.Flush(t.Context())
	ordinals := map[int]bool{}
	for _, b := range sink.batches {
		for _, turn := range b.Turns {
			ordinals[turn.Ordinal] = true
		}
	}
	if len(ordinals) != 1 {
		t.Fatalf("a replayed turn must keep its ordinal: %v", ordinals)
	}
}

func TestTraceparentIsW3CStableAndNilSafe(t *testing.T) {
	r := newRecorder(t, &fakeSink{}, Config{FlushInterval: time.Hour})
	a := r.Begin(info())
	child := a.Start(a.Root(), "AGENT", "agent.turn", observability.SourceAeRuntime, "turn:1", nil)
	got := a.Traceparent(child)
	parts := strings.Split(got, "-")
	if len(parts) != 4 || parts[0] != "00" || parts[1] != a.TraceID() || len(parts[2]) != 16 || parts[3] != "01" {
		t.Fatalf("not a W3C traceparent for this trace: %q", got)
	}
	if again := a.Traceparent(child); again != got {
		t.Fatalf("span ID must be stable: %q != %q", again, got)
	}
	if other := a.Traceparent(a.Root()); other == got {
		t.Fatal("distinct spans must have distinct span IDs")
	}
	var disabled *Attempt
	if disabled.Traceparent(child) != "" || a.Traceparent(nil) != "" {
		t.Fatal("disabled tracing or a missing span must yield no trace context")
	}
}
