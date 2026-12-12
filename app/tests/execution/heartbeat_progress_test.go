package execution_test

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// After each kind of native event, the heartbeat saves exactly what the
// running turn has shown, and then stops writing until something changes.
func TestTheHeartbeatSavesEveryKindOfProgressOnce(t *testing.T) {
	raw := func(kind, body string) []agent.Event {
		return []agent.Event{{Type: kind, Raw: json.RawMessage(body)}}
	}
	for name, events := range map[string][]agent.Event{
		"model":   {agentmock.InitEvent("native-session", "claude-observed")},
		"command": agentmock.CommandEvents(agent.Claude, 1, "go test ./...", true),
		"text":    raw("assistant", `{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"thinking aloud"}]}}`),
		"usage":   raw("assistant", `{"type":"assistant","message":{"id":"m2","content":[],"usage":{"input_tokens":5,"output_tokens":7}}}`),
		"other":   raw("rate_limit_event", `{"type":"rate_limit_event"}`),
	} {
		t.Run(name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria, Heartbeat: 10 * time.Millisecond})
			started := make(chan agent.TurnSpec, 1)
			hang := f.Hang(nil, started)
			hang.Events = events
			f.AssigneeAdapter().Queue(hang)
			f.Start(t)
			<-started

			saved := func() (wfmodel.ExecutionCheckpoint, workflowapi.Execution) {
				records, err := f.DB.LoadExecutions(context.Background())
				if err != nil || len(records) != 1 {
					t.Fatalf("load checkpoints: %d, %v", len(records), err)
				}
				var checkpoint workflow.CheckpointDocument
				if err := json.Unmarshal(records[0].Data, &checkpoint); err != nil {
					t.Fatal(err)
				}
				return records[0], checkpoint.View
			}
			deadline := time.Now().Add(10 * time.Second)
			for {
				_, stored := saved()
				live := f.View(t)
				if len(live.Runs) == 1 && live.Runs[0].Events == len(events)+1 && sameProgress(stored.Runs, live.Runs) &&
					len(stored.Commands) == len(live.Commands) && reflect.DeepEqual(stored.Activity, live.Activity) {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("the checkpoint lags the running turn:\nstored %+v\nlive   %+v", stored.Runs, live.Runs)
				}
				time.Sleep(10 * time.Millisecond)
			}
			before, _ := saved()
			time.Sleep(200 * time.Millisecond) // twenty heartbeats
			if after, _ := saved(); after.Version != before.Version {
				t.Fatalf("an idle turn was saved %d more times", after.Version-before.Version)
			}
			if _, err := f.Service.Stop(f.IssueID); err != nil {
				t.Fatal(err)
			}
			f.Wait(t, workflowapi.PhaseStopped)
		})
	}
}

// sameProgress compares what native events change on a run; the view adds
// values that are computed on reading and never stored.
func sameProgress(stored, live []workflowapi.Run) bool {
	return slices.EqualFunc(stored, live, func(a, b workflowapi.Run) bool {
		return a.TurnID == b.TurnID && a.Events == b.Events && reflect.DeepEqual(a.Context, b.Context) &&
			a.EffectiveModel == b.EffectiveModel && a.ModelCheck == b.ModelCheck
	})
}
