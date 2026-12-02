package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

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
			db, err := OpenCoordination(ctx, filepath.Join(b.TempDir(), "latency.sqlite"), DefaultConfig())
			if err != nil {
				b.Fatal(err)
			}
			defer func() {
				if err := db.Close(); err != nil {
					b.Error(err)
				}
			}()
			seedStreams(b, db, max(streams, 1))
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
						event := store.ExecutionEvent{
							TurnID:   streamTurn(i),
							Sequence: sequence,
							Kind:     "item.completed",
							Payload:  `[{"Kind":"command","Command":"go test ./..."}]`,
							At:       "2026-12-01T00:00:00Z",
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
				if _, err := db.db.ExecContext(ctx, "UPDATE executions SET version = version + 1 WHERE id = 1"); err != nil {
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
func seedStreams(b testing.TB, db *Coordination, streams int) {
	b.Helper()
	const at = "'2026-12-01T00:00:00Z'"
	seeds := []string{
		"INSERT INTO projects(id,name,created_at) VALUES ('p','Fixture'," + at + ")",
		"INSERT INTO issues(uid,created_at,updated_at,record) VALUES ('issue'," + at + "," + at + ",'{}')",
		"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('o','p','Fixture','ACTIVE',0," + at + "," + at + ")",
		"INSERT INTO executions(uid,issue_id,phase,version,checkpoint,created_at,updated_at) VALUES ('execution',1,'IMPLEMENTING',1,'{}'," + at + "," + at + ")",
		"INSERT INTO execution_attempts(execution_id,number,status,started_at,updated_at) VALUES (1,1,'IN_PROGRESS'," + at + "," + at + ")",
	}
	for i := range streams {
		seeds = append(seeds,
			fmt.Sprintf("INSERT INTO participants(id,objective_id,username,agent,role,workdir,created_at) VALUES ('a%d','o','fixture%d','CODEX','Developer','/fixture',%s)", i, i, at),
			fmt.Sprintf("INSERT INTO sessions(id,participant_id,workdir,state,created_at) VALUES ('s%d','a%d','/fixture','ACTIVE',%s)", i, i, at),
			fmt.Sprintf("INSERT INTO turns(id,session_id,seq,trigger,prompt,state,started_at) VALUES ('%s','s%d',1,'HUMAN','fixture','RUNNING',%s)", streamTurn(i), i, at),
			fmt.Sprintf("INSERT INTO execution_runs(attempt_id,turn_id,launch) VALUES (1,'%s','{}')", streamTurn(i)),
		)
	}
	for _, seed := range seeds {
		if _, err := db.db.ExecContext(context.Background(), seed); err != nil {
			b.Fatal(err)
		}
	}
}
