package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// BenchmarkCriticalWriteUnderStreaming measures a synchronous critical write
// (a small transaction) while concurrent runs stream events through
// the batching writer that shares the database writer.
func BenchmarkCriticalWriteUnderStreaming(b *testing.B) {
	for _, streams := range []int{0, 4} {
		name := "idle"
		if streams > 0 {
			name = "4_streaming_runs"
		}
		b.Run(name, func(b *testing.B) {
			ctx := context.Background()
			path := filepath.Join(b.TempDir(), "latency.sqlite")
			db, err := sqlite.OpenStore(ctx, path, sqlite.DefaultConfig())
			if err != nil {
				b.Fatal(err)
			}
			defer func() {
				if err := db.Close(); err != nil {
					b.Error(err)
				}
			}()
			critical := openRaw(b, path)
			seedStreams(b, critical, max(streams, 1))
			writer, err := store.StartEventWriter(ctx, store.DefaultEventConfig(), db.WriteExecutionEvents)
			if err != nil {
				b.Fatal(err)
			}
			streaming, stop := context.WithCancel(ctx)
			var wait sync.WaitGroup
			for i := range streams {
				wait.Add(1)
				go func() {
					defer wait.Done()
					for sequence := 1; ; sequence++ {
						event := wfmodel.ExecutionEvent{
							TurnID:     streamTurn(i),
							Sequence:   sequence,
							Kind:       "item.completed",
							Payload:    `[{"Kind":"command","Command":"go test ./..."}]`,
							OccurredAt: "2026-12-01T00:00:00Z",
						}
						if err := writer.Enqueue(streaming, event); err != nil {
							return
						}
						// About 500 events per second per run, far above a native CLI.
						select {
						case <-streaming.Done():
							return
						case <-time.After(2 * time.Millisecond):
						}
					}
				}()
			}
			latencies := make([]time.Duration, 0, b.N)
			b.ResetTimer()
			for range b.N {
				start := time.Now()
				if _, err := critical.ExecContext(ctx, "UPDATE executions SET version = version + 1 WHERE id = 1"); err != nil {
					b.Fatal(err)
				}
				latencies = append(latencies, time.Since(start))
			}
			b.StopTimer()
			stop()
			wait.Wait()
			if err := writer.Close(ctx); err != nil {
				b.Fatal(err)
			}
			slices.Sort(latencies)
			b.ReportMetric(float64(latencies[(len(latencies)-1)/2].Microseconds()), "p50-us")
			b.ReportMetric(float64(latencies[(len(latencies)-1)*99/100].Microseconds()), "p99-us")
		})
	}
}

func streamTurn(i int) string { return fmt.Sprintf("turn-%d", i) }

// seedStreams records one running turn per stream under a single execution.
func seedStreams(b testing.TB, db *sql.DB, streams int) {
	b.Helper()
	const at = "'2026-12-01T00:00:00Z'"
	seeds := []string{
		"INSERT INTO issues(uid,created_at,updated_at,record) VALUES ('issue'," + at + "," + at + ",'{}')",
		"INSERT INTO executions(uid,issue_id,generation,phase,version,checkpoint,created_at,updated_at) VALUES ('execution',1,'o','IMPLEMENTING',1,'{}'," + at + "," + at + ")",
		"INSERT INTO execution_attempts(execution_id,number,status,started_at,updated_at) VALUES (1,1,'IN_PROGRESS'," + at + "," + at + ")",
	}
	for i := range streams {
		seeds = append(seeds,
			fmt.Sprintf("INSERT INTO execution_participants(id,execution_id,generation,username,agent,role,workdir,created_at) VALUES ('a%d',1,'o','fixture%d','CODEX','Developer','/fixture',%s)", i, i, at),
			fmt.Sprintf("INSERT INTO execution_sessions(id,participant_id,workdir,state,created_at) VALUES ('s%d','a%d','/fixture','ACTIVE',%s)", i, i, at),
			fmt.Sprintf("INSERT INTO execution_turns(id,session_id,seq,trigger,prompt,state,started_at,attempt_id) VALUES ('%s','s%d',1,'HUMAN','fixture','RUNNING',%s,1)", streamTurn(i), i, at),
		)
	}
	for _, seed := range seeds {
		if _, err := db.ExecContext(context.Background(), seed); err != nil {
			b.Fatal(err)
		}
	}
}

// openRaw returns a second handle on the database, for seeding and for writes
// that do not go through a store.
func openRaw(b testing.TB, path string) *sql.DB {
	b.Helper()
	db, err := sqlite.Open(context.Background(), path)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := db.Close(); err != nil {
			b.Error(err)
		}
	})
	return db
}
