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

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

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
						event := models.ExecutionEvent{
							TurnID:     streamTurn(i),
							Sequence:   sequence,
							Kind:       "item.completed",
							Payload:    []models.ExecutionObservation{{Kind: models.ObservationKindCommand, Command: "go test ./..."}},
							OccurredAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
						}
						if err := writer.Enqueue(streaming, event); err != nil {
							return
						}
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

func streamTurn(i int) int64 { return int64(i + 1) }

func seedStreams(b testing.TB, db *sql.DB, streams int) {
	b.Helper()
	const at = "'2026-12-01T00:00:00Z'"
	seeds := []string{
		"INSERT INTO projects(id,name,key,delivery_policy,metadata,created_at,updated_at) VALUES (1,'Fixture','FIX','KEEP_ISOLATED','{}'," + at + "," + at + ")",
		"INSERT INTO roles(id,name,status,metadata,created_at,updated_at) VALUES (1,'Developer','ACTIVE','{}'," + at + "," + at + ")",
	}
	for i := range streams {
		id := i + 1
		seeds = append(seeds,
			fmt.Sprintf("INSERT INTO agents(id,username,name,role_id,status,harness,metadata,created_at,updated_at) VALUES (%d,'fixture%d','Fixture',1,'ACTIVE','CODEX','{}',%s,%s)", id, id, at, at),
			fmt.Sprintf("INSERT INTO issues(id,key,project_id,assignee_id,title,priority,status,workspace_policy,commit_policy,version,created_at,updated_at) VALUES (%d,'FIX-%d',1,%d,'Fixture','NO_PRIORITY','TODO','ISOLATED','NO_COMMITS',1,%s,%s)", id, id, id, at, at),
			fmt.Sprintf("INSERT INTO executions(id,issue_id,phase,version,metadata,created_at,updated_at) VALUES (%d,%d,'RUNNING',1,'{}',%s,%s)", id, id, at, at),
			fmt.Sprintf("INSERT INTO execution_attempts(id,execution_id,number,status,created_at,updated_at) VALUES (%d,%d,1,'IN_PROGRESS',%s,%s)", id, id, at, at),
			fmt.Sprintf("INSERT INTO execution_participants(id,execution_id,agent_id,username,harness,duty,workdir,metadata,created_at,updated_at) VALUES (%d,%d,%d,'fixture%d','CODEX','ASSIGNEE','/fixture','{}',%s,%s)", id, id, id, id, at, at),
			fmt.Sprintf("INSERT INTO execution_sessions(id,participant_id,status,workdir,metadata,created_at,updated_at) VALUES (%d,%d,'ACTIVE','/fixture','{}',%s,%s)", id, id, at, at),
			fmt.Sprintf("INSERT INTO execution_turns(id,session_id,attempt_id,trigger,status,prompt,metadata,created_at,updated_at) VALUES (%d,%d,%d,'HUMAN','RUNNING','fixture','{}',%s,%s)", streamTurn(i), id, id, at, at),
		)
	}
	for _, seed := range seeds {
		if _, err := db.ExecContext(context.Background(), seed); err != nil {
			b.Fatal(err)
		}
	}
}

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
