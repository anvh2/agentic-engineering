package workflow

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/go-logr/logr"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
)

// checkpointStore counts what checkpoints write.
type checkpointStore struct {
	Records
	saves, bytes int
	snapshots    []string // context snapshots written, one entry per write
	err          error
}

func (c *checkpointStore) SaveExecution(_ context.Context, cp wfmodel.ExecutionCheckpoint) error {
	if c.err != nil {
		return c.err
	}
	c.saves++
	c.bytes += len(cp.Data)
	if cp.ContextSnapshots != nil {
		c.snapshots = append(c.snapshots, string(cp.ContextSnapshots))
	}
	return nil
}

// longExecution holds as much recorded activity as an execution keeps.
func longExecution() *execution {
	e := &execution{
		uid: "execution",
		view: workflowapi.Execution{
			IssueID: "issue",
			Phase:   workflowapi.PhaseImplementing,
			Attempt: 1,
			Runs:    []workflowapi.Run{{TurnID: "turn"}},
		},
	}
	for i := range maxCommands {
		e.view.Commands = append(e.view.Commands, workflowapi.Command{
			Command: fmt.Sprintf("go test ./package%d", i),
			Output:  strings.Repeat("o", 1<<10),
		})
	}
	for i := range maxActivity {
		e.view.Activity = append(e.view.Activity, workflowapi.Activity{Text: fmt.Sprintf("activity %d %s", i, strings.Repeat("a", 160))})
	}
	return e
}

func TestHeartbeatSavesOnlyProgress(t *testing.T) {
	durable := &checkpointStore{}
	notified := 0
	s := &Service{
		ctx:     t.Context(),
		durable: durable,
		log:     logr.Discard(),
		notify:  func(string) { notified++ },
	}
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
	if err := s.persistChangedLocked(e); !errors.Is(err, erp.IssueExecutionFailed) {
		t.Fatalf("err = %v", err)
	}
	durable.err = nil
	if err := s.persistChangedLocked(e); err != nil || durable.saves != 3 || e.persistErr != nil {
		t.Fatalf("saves = %d, %v", durable.saves, err)
	}
}

// The context snapshots are written when they change, not with every
// checkpoint: a running turn checkpoints its progress many times.
func TestContextSnapshotsAreWrittenOnlyWhenTheyChange(t *testing.T) {
	durable := &checkpointStore{}
	s := &Service{ctx: t.Context(), durable: durable, log: logr.Discard(), notify: func(string) {}}
	e := longExecution()
	e.contextSnapshots = map[runtimemodel.Duty]runtimeapi.ExecutionContextPreview{runtimemodel.DutyAssignee: {AgentID: "a", BootstrapContent: strings.Repeat("b", 24<<10)}}
	e.snapshotsUnsaved = true
	for range 10 {
		e.view.Runs[0].Context.PhasePromptBytes++
		e.unsaved = true
		if err := s.persistChangedLocked(e); err != nil {
			t.Fatal(err)
		}
	}
	if durable.saves != 10 || len(durable.snapshots) != 1 || !strings.Contains(durable.snapshots[0], `"agentId":"a"`) {
		t.Fatalf("saves %d wrote the snapshots %d times", durable.saves, len(durable.snapshots))
	}
	if strings.Contains(string(must(e.checkpoint())), "bbbb") {
		t.Fatal("the checkpoint still carries the context snapshots")
	}

	// A failed save keeps them pending, so the next save writes them.
	e.snapshotsUnsaved, durable.err = true, errors.New("disk full")
	if err := s.persistLocked(e); !errors.Is(err, erp.IssueExecutionFailed) {
		t.Fatalf("err = %v", err)
	}
	durable.err = nil
	if err := s.persistLocked(e); err != nil || len(durable.snapshots) != 2 || e.snapshotsUnsaved {
		t.Fatalf("snapshots written %d times after a failed save, pending %v, %v", len(durable.snapshots), e.snapshotsUnsaved, err)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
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
