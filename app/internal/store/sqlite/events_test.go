package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
)

func BenchmarkExecutionEventPersistence(b *testing.B) {
	for _, size := range []int{1, 100} {
		b.Run(fmt.Sprintf("batch_%d", size), func(b *testing.B) {
			ctx := context.Background()
			db, err := OpenCoordination(ctx, filepath.Join(b.TempDir(), "bench.sqlite"), DefaultConfig())
			if err != nil {
				b.Fatal(err)
			}
			defer func() {
				if err := db.Close(); err != nil {
					b.Error(err)
				}
			}()
			seeds := []string{
				"INSERT INTO projects(id,name,created_at) VALUES ('p','Fixture','2026-11-29T00:00:00Z')",
				"INSERT INTO issues(uid,created_at,updated_at,record) VALUES ('issue','2026-11-29T00:00:00Z','2026-11-29T00:00:00Z','{}')",
				"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('o','p','Fixture','ACTIVE',0,'2026-11-29T00:00:00Z','2026-11-29T00:00:00Z')",
				"INSERT INTO participants(id,objective_id,username,agent,role,workdir,created_at) VALUES ('a','o','fixture','CODEX','Developer','/fixture','2026-11-29T00:00:00Z')",
				"INSERT INTO sessions(id,participant_id,workdir,state,created_at) VALUES ('s','a','/fixture','ACTIVE','2026-11-29T00:00:00Z')",
				"INSERT INTO turns(id,session_id,seq,trigger,prompt,state,started_at) VALUES ('turn','s',1,'HUMAN','fixture','RUNNING','2026-11-29T00:00:00Z')",
				"INSERT INTO executions(uid,issue_id,phase,version,checkpoint,created_at,updated_at) VALUES ('execution',1,'IMPLEMENTING',1,'{}','2026-11-29T00:00:00Z','2026-11-29T00:00:00Z')",
				"INSERT INTO execution_attempts(execution_id,number,status,started_at,updated_at) VALUES (1,1,'IN_PROGRESS','2026-11-29T00:00:00Z','2026-11-29T00:00:00Z')",
				"INSERT INTO execution_runs(attempt_id,turn_id,launch) VALUES (1,'turn','{}')",
			}
			for _, sql := range seeds {
				if _, err := db.db.ExecContext(ctx, sql); err != nil {
					b.Fatal(err)
				}
			}
			events := make([]wfmodel.ExecutionEvent, size)
			for i := range events {
				events[i] = wfmodel.ExecutionEvent{
					TurnID:  "turn",
					Kind:    "item.completed",
					Payload: "[{\"Kind\":\"command\",\"Command\":\"go test ./...\"}]",
					At:      "2026-11-29T00:00:00Z",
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
