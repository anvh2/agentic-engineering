//go:build duckdbintegration

package duckdb_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
)

// capturingStore keeps every batch it persisted so a test can replay them.
type capturingStore struct {
	*duckdb.Store
	mu      sync.Mutex
	batches []observability.Batch
}

func (c *capturingStore) Ingest(ctx context.Context, b observability.Batch) error {
	if err := c.Store.Ingest(ctx, b); err != nil {
		return err
	}
	c.mu.Lock()
	c.batches = append(c.batches, b)
	c.mu.Unlock()
	return nil
}

func countEvents(t *testing.T, store *duckdb.Store) map[string]int {
	t.Helper()
	detail, err := store.GetTrace(t.Context(), "e", 1)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, e := range detail.Events {
		counts[e.Name+"|"+e.Attributes["message_id"]+e.Attributes["tool_use_id"]]++
	}
	return counts
}

// Keyed request and tool observations stay one stored row when they are
// submitted again after persistence and after the database is closed and
// reopened; the same provider ID in another turn remains a separate row.
func TestNativeRequestAndToolEventsAreDurablyIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "observability.duckdb")
	store, closeStore := reopen(t, path)
	capture := &capturingStore{Store: store}
	recorder, err := tracing.New(capture, tracing.Config{FlushInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	attemptInfo := tracing.AttemptInfo{
		ProjectUID:   "p",
		IssueUID:     "i",
		ExecutionUID: "e",
		Attempt:      1,
		Name:         "Run",
	}
	attempt := recorder.Begin(attemptInfo)
	first := attempt.Start(attempt.Root(), "AGENT", "agent.turn", observability.SourceAeRuntime, "turn:1", nil)
	second := attempt.Start(attempt.Root(), "AGENT", "agent.turn", observability.SourceAeRuntime, "turn:2", nil)
	first.EventOnce("model.request", "msg_1", map[string]string{"message_id": "msg_1"})
	first.EventOnce("model.request", "msg_1", map[string]string{"message_id": "msg_1"}) // duplicate before persistence
	first.EventOnce("tool.call", "tu_1", map[string]string{"tool_use_id": "tu_1"})
	second.EventOnce("tool.call", "tu_1", map[string]string{"tool_use_id": "tu_1"}) // same ID, another turn
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err, recorder.Stats().LastError)
	}
	// Duplicate after persistence, in the same process: identical payloads are
	// accepted by UID and add nothing.
	capture.mu.Lock()
	persisted := append([]observability.Batch(nil), capture.batches...)
	capture.mu.Unlock()
	for _, b := range persisted {
		if err := store.Ingest(t.Context(), b); err != nil {
			t.Fatalf("replay after persistence: %v", err)
		}
	}
	if err := recorder.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	closeStore()

	store, closeStore = reopen(t, path)
	defer closeStore()
	for _, b := range persisted { // duplicate after restart
		if err := store.Ingest(t.Context(), b); err != nil {
			t.Fatalf("replay after reopen: %v", err)
		}
	}
	counts := countEvents(t, store)
	if counts["model.request|msg_1"] != 1 || counts["tool.call|tu_1"] != 2 {
		t.Fatalf("durable idempotency: %v", counts)
	}
}
