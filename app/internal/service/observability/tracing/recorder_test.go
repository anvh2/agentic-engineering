package tracing

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr/funcr"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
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
	return AttemptInfo{
		ProjectUID:   "p",
		IssueUID:     "i",
		ExecutionUID: "e",
		Attempt:      1,
		Name:         "Run",
	}
}

func TestSessionFallbackRejectsReusedSession(t *testing.T) {
	r := newRecorder(t, &fakeSink{}, Config{})
	a := r.Begin(info())
	first := a.Start(a.Root(), "AGENT", "first", observability.SourceAeRuntime, "first", nil)
	a.BindSession(first, "session-1")
	if got, ok := r.sessionFor("session-1"); !ok || got.span != first {
		t.Fatal("one session binding must resolve")
	}
	a.BindSession(first, "session-1") // duplicate notification is not ambiguous
	if _, ok := r.sessionFor("session-1"); !ok {
		t.Fatal("duplicate binding must retain exact correlation")
	}
	second := a.Start(a.Root(), "AGENT", "second", observability.SourceAeRuntime, "second", nil)
	a.BindSession(second, "session-1")
	if _, ok := r.sessionFor("session-1"); ok {
		t.Fatal("delayed session-only telemetry could name either turn")
	}
	if got := r.attemptFor(a.TraceID()); got != a {
		t.Fatal("W3C trace correlation must remain available")
	}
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
	sink := &fakeSink{
		fail: func(b observability.Batch) error {
			for _, s := range b.Spans {
				if s.Name == poison {
					return errors.New("rejected")
				}
			}
			return nil
		},
	}
	r := newRecorder(t, sink, Config{Retries: 1, RetryBackoff: time.Millisecond, FlushInterval: time.Hour})
	a := r.Begin(info())
	a.Start(a.Root(), "STEP", poison, observability.SourceAeRuntime, "bad", nil)
	a.Start(a.Root(), "STEP", "good", observability.SourceAeRuntime, "good", nil)
	var incomplete *IncompleteError
	if err := r.Flush(t.Context()); !errors.Is(err, ErrIncomplete) || !errors.As(err, &incomplete) || incomplete.Failed != 1 {
		t.Fatalf("flush must report the lost fragment instead of success: %v", err)
	}
	s := r.Stats()
	if s.Pending != 0 || s.Failed != 1 || s.Retried == 0 || s.LastError == "" || sink.spans() != 2 {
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

// ctxSink honours cancellation; it blocks until released or cancelled.
type ctxSink struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	written int
}

func (c *ctxSink) Ingest(ctx context.Context, _ observability.Batch) error {
	c.once.Do(func() { close(c.started) })
	select {
	case <-c.release:
		c.mu.Lock()
		c.written++
		c.mu.Unlock()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *ctxSink) writes() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.written
}

func TestExpiredShutdownCancelsWriterAndAbandonsPendingWork(t *testing.T) {
	sink := &ctxSink{started: make(chan struct{}), release: make(chan struct{})}
	r, err := New(sink, Config{FlushInterval: time.Millisecond, Retries: 3, RetryBackoff: time.Hour, QueueSize: 16})
	if err != nil {
		t.Fatal(err)
	}
	a := r.Begin(info())
	<-sink.started
	for i := range 4 {
		a.Start(a.Root(), "STEP", "queued", observability.SourceAeRuntime, "k"+string(rune('a'+i)), nil)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := r.Close(ctx); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrWriterRunning) {
		t.Fatalf("an expired deadline must cancel the writer and still terminate it: %v", err)
	}
	select {
	case <-r.Done():
	default:
		t.Fatal("writer must have terminated when Close returned")
	}
	s := r.Stats()
	if s.Pending != 0 || s.Persisted != 0 || s.Failed+s.Abandoned != s.Submitted {
		t.Fatalf("every accepted fragment must settle as failed or abandoned, never vanish: %+v", s)
	}
	if sink.writes() != 0 {
		t.Fatal("nothing may be written after cancellation")
	}
	health, known := r.Health(a.TraceUID())
	if !known || health.Complete() || health.Pending != 0 {
		t.Fatalf("a trace that lost fragments must not look complete: %+v", health)
	}
}

func TestRetryBackoffIsCancelledByShutdown(t *testing.T) {
	sink := &fakeSink{fail: func(observability.Batch) error { return errors.New("down") }}
	r, err := New(sink, Config{FlushInterval: time.Hour, Retries: 5, RetryBackoff: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	a := r.Begin(info())
	a.Start(a.Root(), "STEP", "x", observability.SourceAeRuntime, "x", nil)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = r.Close(ctx)
	if time.Since(start) > time.Second || errors.Is(err, ErrWriterRunning) {
		t.Fatalf("shutdown must not wait out an hour of backoff: %v after %s", err, time.Since(start))
	}
}

func TestWriterThatIgnoresCancellationIsReportedNotAssumedStopped(t *testing.T) {
	sink := &fakeSink{block: make(chan struct{})}
	r, err := New(sink, Config{FlushInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	r.Begin(info())
	time.Sleep(20 * time.Millisecond)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := r.Close(ctx); !errors.Is(err, ErrWriterRunning) {
		t.Fatalf("the owner must be told the sink is still in use: %v", err)
	}
	close(sink.block)
	select {
	case <-r.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("writer must exit once the sink returns")
	}
}

func TestLossIsPersistedAsAnEventOnTheNextSuccessfulWrite(t *testing.T) {
	failFirst := true
	sink := &fakeSink{
		fail: func(observability.Batch) error {
			if failFirst {
				failFirst = false
				return errors.New("transient")
			}
			return nil
		},
	}
	r := newRecorder(t, sink, Config{Retries: -1, FlushInterval: time.Hour})
	a := r.Begin(info())
	if err := r.Flush(t.Context()); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("first fragment failed: %v", err)
	}
	a.Start(a.Root(), "STEP", "later", observability.SourceAeRuntime, "later", nil)
	if err := r.Flush(t.Context()); err != nil {
		t.Fatalf("later window lost nothing: %v", err)
	}
	var found bool
	sink.mu.Lock()
	for _, b := range sink.batches {
		for _, e := range b.Events {
			if e.Name == LossEventName && e.Attributes["failed"] == "1" {
				found = true
			}
		}
	}
	sink.mu.Unlock()
	if !found {
		t.Fatal("the trace must carry a persisted loss marker so it can be shown as partial")
	}
}

func TestSubmittedIsNotEvidenceOfPersistence(t *testing.T) {
	sink := &ctxSink{started: make(chan struct{}), release: make(chan struct{})}
	r := newRecorder(t, sink, Config{FlushInterval: time.Millisecond})
	r.Begin(info())
	<-sink.started
	if s := r.Stats(); s.Submitted != 1 || s.Persisted != 0 || s.Pending != 1 {
		t.Fatalf("an accepted but unwritten fragment is pending: %+v", s)
	}
	close(sink.release)
	if err := r.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := r.Stats(); s.Persisted != 1 || s.Pending != 0 {
		t.Fatalf("persisted only after commit: %+v", s)
	}
}

// A provider record conflicting with an already stored UID stays visible as an
// anomaly (counted, LastError set), is not retried and is not loss. A runtime
// record that conflicts is still a failure.
func TestConflictingReplayIsLossOnlyForRuntimeRecords(t *testing.T) {
	sink := &fakeSink{fail: func(observability.Batch) error { return observability.ErrConflictingReplay }}
	recorder, err := New(sink, Config{FlushInterval: time.Millisecond, RetryBackoff: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(context.Background()) }()
	trace := observability.Trace{UID: "t"}
	recorder.Submit(observability.Batch{
		Trace:  trace,
		Events: []observability.Event{{UID: "p", Source: observability.SourceNativeHarness}},
	})
	_ = recorder.Flush(t.Context())
	if s := recorder.Stats(); s.ConflictingReplays != 1 || s.Failed != 0 || s.Retried != 0 || s.LastError == "" {
		t.Fatalf("provider conflict is an anomaly, not loss: %+v", s)
	}
	recorder.Submit(observability.Batch{
		Trace:  trace,
		Events: []observability.Event{{UID: "r", Source: observability.SourceAeRuntime}},
	})
	if err := recorder.Flush(t.Context()); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("a conflicting runtime record must be reported as loss: %v", err)
	}
	if s := recorder.Stats(); s.ConflictingReplays != 1 || s.Failed != 1 || s.Retried != 0 {
		t.Fatalf("runtime conflict: %+v", s)
	}
}

// Every run of an attempt records the budget in effect. Only the first snapshot
// may be submitted: a resubmission with another timestamp or limit conflicts.
func TestBudgetSnapshotIsSubmittedOncePerAttempt(t *testing.T) {
	sink := &fakeSink{}
	r := newRecorder(t, sink, Config{})
	attempt := r.Begin(info())
	first, second := int64(100), int64(200)
	attempt.Budget("start", &first, nil, observability.CoverageStatusUnavailable)
	attempt.Budget("start", &second, nil, observability.CoverageStatusUnavailable)
	if err := r.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	var limits []int64
	for _, batch := range sink.batches {
		for _, budget := range batch.Budgets {
			limits = append(limits, *budget.LimitMicroUSD)
		}
	}
	if len(limits) != 1 || limits[0] != first {
		t.Fatalf("budget snapshots = %v, want only the first", limits)
	}
}

func TestLostFragmentIsLogged(t *testing.T) {
	var (
		mu    sync.Mutex
		lines []string
	)
	log := funcr.New(func(_, args string) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, args)
	}, funcr.Options{})
	sink := &fakeSink{fail: func(observability.Batch) error { return errors.New("store refused") }}
	r := newRecorder(t, sink, Config{Log: log, RetryBackoff: time.Millisecond})
	r.Begin(info())
	if err := r.Flush(t.Context()); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("flush = %v, want a reported loss", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(lines) == 0 || !strings.Contains(lines[0], "telemetry fragment not persisted") || !strings.Contains(lines[0], "store refused") {
		t.Fatalf("log lines = %q", lines)
	}
}
