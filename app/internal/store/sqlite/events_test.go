package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// seedRunningTurn stores the turn "turn" of an attempt, which events attach to.
func seedRunningTurn(tb testing.TB, db *sql.DB) {
	tb.Helper()
	const at = "'2026-11-29T00:00:00Z'"
	for _, statement := range []string{
		"INSERT INTO issues(uid,created_at,updated_at,record) VALUES ('issue'," + at + "," + at + ",'{}')",
		"INSERT INTO executions(uid,issue_id,generation,phase,version,checkpoint,created_at,updated_at) VALUES ('execution',1,'o','IMPLEMENTING',1,'{}'," + at + "," + at + ")",
		"INSERT INTO execution_attempts(execution_id,number,status,started_at,updated_at) VALUES (1,1,'IN_PROGRESS'," + at + "," + at + ")",
		"INSERT INTO execution_participants(id,execution_id,generation,username,agent,role,workdir,created_at,duty) VALUES ('a',1,'o','fixture','CODEX','Developer','/fixture'," + at + ",'ASSIGNEE')",
		"INSERT INTO execution_sessions(id,participant_id,workdir,state,created_at) VALUES ('s','a','/fixture','ACTIVE'," + at + ")",
		"INSERT INTO execution_turns(id,session_id,seq,trigger,prompt,state,started_at,attempt_id) VALUES ('turn','s',1,'HUMAN','fixture','RUNNING'," + at + ",1)",
	} {
		if _, err := db.ExecContext(context.Background(), statement); err != nil {
			tb.Fatalf("seed running turn: %v", err)
		}
	}
}

// An event written again is kept once; a different event under the same
// sequence is refused.
func TestWriteExecutionEventsRefusesAChangedReplay(t *testing.T) {
	ctx := context.Background()
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "events.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	seedRunningTurn(t, db.db)
	event := wfmodel.ExecutionEvent{
		TurnID:     "turn",
		Sequence:   1,
		Kind:       "item.completed",
		Payload:    "[]",
		OccurredAt: "2026-11-29T00:00:00Z",
	}
	for range 2 {
		if err := db.WriteExecutionEvents(ctx, []wfmodel.ExecutionEvent{event}); err != nil {
			t.Fatal(err)
		}
	}
	changed := event
	changed.Payload = "[1]"
	if err := db.WriteExecutionEvents(ctx, []wfmodel.ExecutionEvent{changed}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a changed replay: %v", err)
	}
	stored, err := db.RecentExecutionEvents(ctx, "execution", 10)
	if err != nil || len(stored) != 1 || stored[0] != event {
		t.Fatalf("events = %+v, %v", stored, err)
	}
}

func BenchmarkExecutionEventPersistence(b *testing.B) {
	for _, size := range []int{1, 100} {
		b.Run(fmt.Sprintf("batch_%d", size), func(b *testing.B) {
			ctx := context.Background()
			db, err := OpenStore(ctx, filepath.Join(b.TempDir(), "bench.sqlite"), DefaultConfig())
			if err != nil {
				b.Fatal(err)
			}
			defer func() {
				if err := db.Close(); err != nil {
					b.Error(err)
				}
			}()
			seedRunningTurn(b, db.db)
			events := make([]wfmodel.ExecutionEvent, size)
			for i := range events {
				events[i] = wfmodel.ExecutionEvent{
					TurnID:     "turn",
					Kind:       "item.completed",
					Payload:    "[{\"Kind\":\"command\",\"Command\":\"go test ./...\"}]",
					OccurredAt: "2026-11-29T00:00:00Z",
				}
			}
			b.ResetTimer()
			for i := range b.N {
				for j := range events {
					events[j].Sequence = i*size + j + 1
				}
				if err := db.WriteExecutionEvents(ctx, events); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(b.N*size)/b.Elapsed().Seconds(), "events/s")
		})
	}
}
