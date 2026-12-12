package tracing

import (
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

func TestAttemptRecentUIDMemoryIsBounded(t *testing.T) {
	a := &Attempt{sent: map[string]uint64{}}
	for i := 0; i < 2048; i++ {
		if !a.once(strconv.Itoa(i)) {
			t.Fatalf("new UID %d rejected", i)
		}
	}
	if len(a.sent) != 512 || len(a.sentOrder) != 512 {
		t.Fatalf("recent UID memory grew: map=%d order=%d", len(a.sent), len(a.sentOrder))
	}
	if a.once("2047") {
		t.Fatal("recent duplicate accepted")
	}
	if !a.once("0") { // durable store handles replays outside the recent window
		t.Fatal("old UID did not reach persistence boundary")
	}
	a.unmark("0")
	if !a.once("0") {
		t.Fatal("rejected submission could not retry")
	}
	if len(a.sent) > 512 || len(a.sentOrder) != 512 {
		t.Fatal("retry bypassed recent UID bound")
	}
}

// saturated returns an attempt whose recorder refuses the next submission: the
// writer is held inside the sink and the one-slot queue is already full.
// release lets the writer continue.
func saturated(t *testing.T) (r *Recorder, a *Attempt, sink *fakeSink, release func()) {
	t.Helper()
	sink = &fakeSink{block: make(chan struct{})}
	release = sync.OnceFunc(func() { close(sink.block) })
	r = newRecorder(t, sink, Config{QueueSize: 1, BatchRows: 1})
	t.Cleanup(release) // runs before the recorder's Close
	a = r.Begin(info())
	// The writer takes the root fragment and blocks, which frees the only slot.
	for deadline := time.Now().Add(5 * time.Second); r.Stats().Queued != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the writer did not take the first fragment")
		}
	}
	a.Configuration("filler", nil)
	return r, a, sink, release
}

func (f *fakeSink) budgets() []observability.BudgetSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []observability.BudgetSnapshot
	for _, batch := range f.batches {
		out = append(out, batch.Budgets...)
	}
	return out
}

// A refused submission records nothing, so the same key must be able to try
// again, with the snapshot first taken rather than what the later call saw.
func TestRefusedBudgetSnapshotIsRetriedUnchanged(t *testing.T) {
	r, a, sink, release := saturated(t)
	first, second := int64(100), int64(200)
	a.Budget("start", &first, &first, observability.CoverageStatusPartial)
	taken := time.Now().UTC()
	if dropped := r.Stats().Dropped; dropped != 1 {
		t.Fatalf("setup: dropped = %d, want the budget snapshot refused", dropped)
	}
	release()
	if err := r.Flush(t.Context()); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("the refusal must be reported as loss: %v", err)
	}
	for !time.Now().UTC().After(taken) {
	}
	first = 999 // the retained snapshot must not follow the caller's variable
	a.Budget("start", &second, &second, observability.CoverageStatusComplete)
	if err := r.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.Budget("start", &second, &second, observability.CoverageStatusComplete)
	if err := r.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := sink.budgets()
	if len(got) != 1 {
		t.Fatalf("budget snapshots = %d, want exactly one", len(got))
	}
	b := got[0]
	if b.UID != uid("budget", a.trace.UID, "start") || *b.LimitMicroUSD != 100 || *b.KnownSpendMicroUSD != 100 ||
		b.CoverageStatus != observability.CoverageStatusPartial || b.RecordedAt.After(taken) {
		t.Fatalf("snapshot changed on retry: %+v limit=%d spend=%d taken=%v", b, *b.LimitMicroUSD, *b.KnownSpendMicroUSD, taken)
	}
	if health, _ := r.Health(a.TraceUID()); health.Dropped != 1 || health.Failed != 0 || health.Pending != 0 {
		t.Fatalf("the earlier loss must stay counted: %+v", health)
	}
}

func TestConcurrentBudgetRetriesSubmitOnce(t *testing.T) {
	r, a, sink, release := saturated(t)
	limit := int64(100)
	a.Budget("start", &limit, nil, observability.CoverageStatusUnavailable)
	release()
	if err := r.Flush(t.Context()); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("setup: %v", err)
	}
	submitted := r.Stats().Submitted
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			a.Budget("start", &limit, nil, observability.CoverageStatusUnavailable)
		}()
	}
	close(start)
	wg.Wait()
	if err := r.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := r.Stats().Submitted - submitted; got != 1 {
		t.Fatalf("accepted submissions = %d, want 1", got)
	}
	if got := len(sink.budgets()); got != 1 {
		t.Fatalf("budget snapshots = %d, want 1", got)
	}
}

func (f *fakeSink) events(name string) []observability.Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []observability.Event
	for _, b := range f.batches {
		for _, e := range b.Events {
			if e.Name == name {
				out = append(out, e)
			}
		}
	}
	return out
}

// Concurrent delivery of the same native observation is submitted once.
func TestEventOnceSubmitsConcurrentDuplicatesOnce(t *testing.T) {
	sink := &fakeSink{}
	r := newRecorder(t, sink, Config{FlushInterval: time.Hour})
	a := r.Begin(info())
	turn := a.Start(a.Root(), "AGENT", "agent.turn", observability.SourceAeRuntime, "turn:1", nil)
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			turn.EventOnce("model.request", "msg_1", map[string]string{"message_id": "msg_1"})
		}()
	}
	wg.Wait()
	if err := r.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := sink.events("model.request"); len(got) != 1 {
		t.Fatalf("concurrent duplicates persisted %d times", len(got))
	}
}

// The same provider ID in two turns is two observations; the key is scoped to
// its turn span, and it is stable so a re-submission maps to the same row.
func TestEventOnceKeysAreScopedToTheTurnAndStable(t *testing.T) {
	sink := &fakeSink{}
	r := newRecorder(t, sink, Config{FlushInterval: time.Hour})
	a := r.Begin(info())
	first := a.Start(a.Root(), "AGENT", "agent.turn", observability.SourceAeRuntime, "turn:1", nil)
	second := a.Start(a.Root(), "AGENT", "agent.turn", observability.SourceAeRuntime, "turn:2", nil)
	first.EventOnce("tool.call", "tu_1", nil)
	second.EventOnce("tool.call", "tu_1", nil)
	first.EventOnce("tool.call", "", nil) // an unknown ID is not merged with anything
	first.EventOnce("tool.call", "", nil)
	if err := r.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := sink.events("tool.call")
	if len(got) != 4 || got[0].UID == got[1].UID || got[2].UID == got[3].UID {
		t.Fatalf("turn scoping: %+v", got)
	}
	if got[0].UID != uid("event", first.UID(), "tool.call", "native", "tu_1") {
		t.Fatal("keyed event UID is not derived from its span and native ID")
	}
}

// A persistence failure of a keyed observation is reported as loss and the
// submission can be retried; it is never acknowledged as stored.
func TestEventOncePersistenceFailureIsReported(t *testing.T) {
	sink := &fakeSink{
		fail: func(b observability.Batch) error {
			for _, e := range b.Events {
				if e.Name == "model.request" {
					return errors.New("disk full")
				}
			}
			return nil
		},
	}
	r := newRecorder(t, sink, Config{Retries: 1, RetryBackoff: time.Millisecond, FlushInterval: time.Hour})
	a := r.Begin(info())
	turn := a.Start(a.Root(), "AGENT", "agent.turn", observability.SourceAeRuntime, "turn:1", nil)
	turn.EventOnce("model.request", "msg_1", nil)
	var incomplete *IncompleteError
	if err := r.Flush(t.Context()); !errors.As(err, &incomplete) || incomplete.Failed != 1 {
		t.Fatalf("lost keyed event not reported: %v", err)
	}
	if len(sink.events("model.request")) != 0 {
		t.Fatal("failed event recorded as stored")
	}
}
