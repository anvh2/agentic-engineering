package tracing

import (
	"errors"
	"sync"
	"testing"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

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
