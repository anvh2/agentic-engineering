package issues

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// checkpointStore counts what checkpoints write.
type checkpointStore struct {
	store.Executions
	saves, bytes int
	err          error
}

func (c *checkpointStore) SaveExecution(_ context.Context, cp store.ExecutionCheckpoint) error {
	if c.err != nil {
		return c.err
	}
	c.saves++
	c.bytes += len(cp.Data)
	return nil
}

// longExecution holds as much recorded activity as an execution keeps.
func longExecution() *execution {
	e := &execution{uid: "execution", view: Execution{IssueID: "issue", Phase: PhaseImplementing, Attempt: 1, Runs: []Run{{TurnID: "turn"}}}}
	for i := range maxCommands {
		e.view.Commands = append(e.view.Commands, Command{Command: fmt.Sprintf("go test ./package%d", i), Output: strings.Repeat("o", 1<<10)})
	}
	for i := range maxActivity {
		e.view.Activity = append(e.view.Activity, Activity{Text: fmt.Sprintf("activity %d %s", i, strings.Repeat("a", 160))})
	}
	return e
}

func TestHeartbeatSavesOnlyProgress(t *testing.T) {
	durable := &checkpointStore{}
	notified := 0
	s := &Service{ctx: t.Context(), durable: durable, log: logr.Discard(), notify: func(string) { notified++ }}
	e := longExecution()
	if err := s.persistLocked(e); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if err := s.persistChangedLocked(e); err != nil {
			t.Fatal(err)
		}
	}
	if durable.saves != 1 || notified != 1 {
		t.Fatalf("100 idle heartbeats made %d saves and %d notifications", durable.saves-1, notified-1)
	}

	// Progress that adds no activity, such as usage counters, is still saved.
	e.view.Runs[0].Context.PhasePromptBytes++
	e.unsaved = true
	if err := s.persistChangedLocked(e); err != nil || durable.saves != 2 {
		t.Fatalf("saves = %d, %v", durable.saves, err)
	}

	// A change whose save failed is saved by the next heartbeat.
	e.view.Runs[0].Context.PhasePromptBytes++
	e.unsaved = true
	durable.err = errors.New("disk full")
	if err := s.persistChangedLocked(e); !errors.Is(err, ErrExecutionFailed) {
		t.Fatalf("err = %v", err)
	}
	durable.err = nil
	if err := s.persistChangedLocked(e); err != nil || durable.saves != 3 || e.persistErr != nil {
		t.Fatalf("saves = %d, %v", durable.saves, err)
	}
}

func BenchmarkIdleHeartbeat(b *testing.B) {
	for name, beat := range map[string]func(*Service, *execution) error{
		"always": (*Service).persistLocked, "changed": (*Service).persistChangedLocked,
	} {
		b.Run(name, func(b *testing.B) {
			durable := &checkpointStore{}
			s := &Service{ctx: b.Context(), durable: durable, log: logr.Discard(), notify: func(string) {}}
			e := longExecution()
			if err := s.persistLocked(e); err != nil {
				b.Fatal(err)
			}
			durable.bytes = 0
			b.ReportAllocs()
			for b.Loop() {
				if err := beat(s, e); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(durable.bytes)/float64(b.N), "written-B/op")
		})
	}
}
