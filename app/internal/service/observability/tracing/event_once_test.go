package tracing

import (
	"errors"
	"sync"
	"testing"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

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
	sink := &fakeSink{fail: func(b observability.Batch) error {
		for _, e := range b.Events {
			if e.Name == "model.request" {
				return errors.New("disk full")
			}
		}
		return nil
	}}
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
