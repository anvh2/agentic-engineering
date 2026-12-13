package store_test

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// TestStreamingLoadKeepsEveryEventInOrder pushes concurrent native event
// streams through the batching writer as fast as it accepts them, and checks
// what must hold under load: no dropped or duplicated event, per-run order, a
// terminal flush that makes everything durable, and no leaked goroutines. It
// logs throughput, enqueue latency (which grows under backpressure), heap and
// CPU so the numbers can be quoted; they are not pass/fail thresholds.
func TestStreamingLoadKeepsEveryEventInOrder(t *testing.T) {
	const (
		streams   = 8
		perStream = 3000
	)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "load.sqlite")
	db, err := sqlite.OpenStore(ctx, path, sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	raw := openRaw(t, path)
	seedStreams(t, raw, streams)
	goroutinesBefore := runtime.NumGoroutine()
	var heapBefore, heapAfter runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&heapBefore)
	var cpuBefore syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &cpuBefore); err != nil {
		t.Fatal(err)
	}

	writer, err := store.StartEventWriter(ctx, store.DefaultEventConfig(), db.WriteExecutionEvents)
	if err != nil {
		t.Fatal(err)
	}
	latencies := make([][]time.Duration, streams)
	var wait sync.WaitGroup
	start := time.Now()
	for i := range streams {
		wait.Add(1)
		go func() {
			defer wait.Done()
			latencies[i] = make([]time.Duration, 0, perStream)
			for sequence := 1; sequence <= perStream; sequence++ {
				begin := time.Now()
				executionEvent := wfmodel.ExecutionEvent{
					TurnID:     streamTurn(i),
					Sequence:   sequence,
					Kind:       "item.completed",
					Payload:    `[{"Kind":"command","Command":"go test ./..."}]`,
					OccurredAt: "2026-12-01T00:00:00Z",
				}
				err := writer.Enqueue(ctx, executionEvent)
				if err != nil {
					t.Errorf("enqueue stream %d event %d: %v", i, sequence, err)
					return
				}
				latencies[i] = append(latencies[i], time.Since(begin))
			}
		}()
	}
	wait.Wait()
	enqueued := time.Since(start)
	flushStart := time.Now()
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	flush := time.Since(flushStart)
	total := time.Since(start)
	if err := writer.Close(ctx); err != nil {
		t.Fatal(err)
	}

	// Everything is durable, once, and in order per run.
	var count int
	if err := raw.QueryRowContext(ctx, "SELECT COUNT(*) FROM execution_events").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != streams*perStream {
		t.Fatalf("persisted %d events, want %d", count, streams*perStream)
	}
	var disordered int
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM (
		SELECT turn_id, COUNT(*) AS n, MIN(sequence) AS lo, MAX(sequence) AS hi FROM execution_events GROUP BY turn_id
		HAVING n != ? OR lo != 1 OR hi != ?)`, perStream, perStream).Scan(&disordered); err != nil {
		t.Fatal(err)
	}
	if disordered != 0 {
		t.Fatalf("%d streams have gaps or duplicates", disordered)
	}

	var all []time.Duration
	for _, l := range latencies {
		all = append(all, l...)
	}
	slices.Sort(all)
	at := func(p int) time.Duration { return all[(len(all)-1)*p/100] }
	runtime.GC()
	runtime.ReadMemStats(&heapAfter)
	var cpuAfter syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &cpuAfter); err != nil {
		t.Fatal(err)
	}
	cpu := time.Duration(cpuAfter.Utime.Nano()+cpuAfter.Stime.Nano()) - time.Duration(cpuBefore.Utime.Nano()+cpuBefore.Stime.Nano())
	t.Logf("streams=%d events=%d enqueue=%s flush=%s total=%s throughput=%.0f events/s", streams, count, enqueued, flush, total, float64(count)/total.Seconds())
	t.Logf("enqueue latency p50=%s p95=%s p99=%s max=%s", at(50), at(95), at(99), all[len(all)-1])
	t.Logf("cpu=%s (%.0f%% of one core) heap before=%d KiB after=%d KiB peak-sys=%d KiB", cpu, 100*cpu.Seconds()/total.Seconds(),
		heapBefore.HeapAlloc>>10, heapAfter.HeapAlloc>>10, heapAfter.Sys>>10)

	// The writer's goroutines end with Close.
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > goroutinesBefore && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > goroutinesBefore {
		t.Fatalf("goroutines before=%d after=%d", goroutinesBefore, after)
	}
}
