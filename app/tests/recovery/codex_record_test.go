package recovery_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// rolloutLine is one line of a Codex session record.
func rolloutLine(t *testing.T, at time.Time, kind string, payload map[string]any) string {
	t.Helper()
	line, err := json.Marshal(map[string]any{"timestamp": at.UTC().Format(time.RFC3339Nano), "type": kind, "payload": payload})
	if err != nil {
		t.Fatal(err)
	}
	return string(line) + "\n"
}

// rolloutCommand is one exec call that ran a single shell command and finished.
func rolloutCommand(t *testing.T, at time.Time, id, command string, exit int, output string) string {
	t.Helper()
	script := fmt.Sprintf("text(await tools.exec_command({cmd:%q,\"max_output_tokens\":1000}));", command)
	call := rolloutLine(t, at, "response_item", map[string]any{"type": "custom_tool_call", "name": "exec", "call_id": id, "input": script})
	result, err := json.Marshal(map[string]any{"exit_code": exit, "output": output})
	if err != nil {
		t.Fatal(err)
	}
	parts := []map[string]string{{"type": "input_text", "text": "Script completed"}, {"type": "input_text", "text": string(result)}}
	return call + rolloutLine(t, at, "response_item", map[string]any{"type": "custom_tool_call_output", "call_id": id, "output": parts})
}

const lostModel = "gpt-test"

// lostTotal is the thread's running token total when the lost turn stopped, in
// the shape Codex records it.
var lostTotal = map[string]int64{
	"input_tokens": 140786, "cached_input_tokens": 125568, "cache_write_input_tokens": 0,
	"output_tokens": 922, "reasoning_output_tokens": 180,
}

func rolloutTokens(t *testing.T, at time.Time, total map[string]int64) string {
	t.Helper()
	return rolloutLine(t, at, "event_msg", map[string]any{"type": "token_count", "info": map[string]any{"total_token_usage": total}})
}

// writeCodexRecord stores a session record for the thread under a Codex home.
func writeCodexRecord(t *testing.T, home, thread, record string) {
	t.Helper()
	dir := filepath.Join(home, "sessions", "2026", "12", "10")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rollout-2026-12-10T07-42-03-"+thread+".jsonl"), []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}
}

func recoveredCodexRun(t *testing.T, home string, record func(thread string, started time.Time) string) (workflowapi.Execution, *execfixture.Fixture) {
	t.Helper()
	t.Setenv("CODEX_HOME", home)
	seed, point := crashApplication(t, teammodel.HarnessCodex)
	writeCodexRecord(t, home, point.Session, record(point.Session, time.Now()))
	options, _ := crashAppOptions(teammodel.HarnessCodex)
	f := execfixture.Open(t, seed, options)
	return f.View(t), f
}

// A Codex turn the application lost ran on after the crash and may have run
// commands the stream never reported. The restart reads the session record and
// adds them, once, with their source and exit status.
func TestRestartRecoversTheCommandsALostCodexTurnRan(t *testing.T) {
	view, f := recoveredCodexRun(t, t.TempDir(), func(thread string, now time.Time) string {
		return rolloutLine(t, now, "event_msg", map[string]any{"type": "task_started", "turn_id": "turn-1"}) +
			rolloutLine(t, now, "turn_context", map[string]any{"turn_id": "turn-1", "model": lostModel, "effort": "medium"}) +
			rolloutCommand(t, now, "c1", "go test ./...", 0, "ok") + // streamed before the crash
			rolloutCommand(t, now, "c2", "git commit -m probe", 128, "index.lock: Operation not permitted") +
			rolloutTokens(t, now, lostTotal) +
			rolloutLine(t, now, "event_msg", map[string]any{"type": "turn_aborted", "turn_id": "turn-1", "reason": "interrupted"})
	})
	if len(view.Runs) != 1 {
		t.Fatalf("runs = %+v", view.Runs)
	}
	run := view.Runs[0]
	if run.CommandTelemetry != agent.CommandTelemetryReconciled || run.CommandsReconciled != 1 {
		t.Fatalf("telemetry = %q with %d recovered (%s), want RECONCILED with 1", run.CommandTelemetry, run.CommandsReconciled, run.CommandTelemetryReason)
	}
	var recovered, streamed int
	for _, command := range view.Commands {
		switch {
		case command.Command == "git commit -m probe" && command.Source == agent.CommandSourceRollout && command.Failed && command.ExitCode != nil && *command.ExitCode == 128:
			recovered++
		case command.Command == "go test ./...":
			streamed++
		}
	}
	if recovered != 1 || streamed != 1 {
		t.Fatalf("recovered=%d streamed=%d, want the refused commit once and the streamed command once: %+v", recovered, streamed, view.Commands)
	}
	if !slices.ContainsFunc(view.Activity, func(a workflowapi.Activity) bool {
		return strings.Contains(a.Text, "recovered from the Codex session record")
	}) {
		t.Fatalf("no telemetry note: %+v", view.Activity)
	}

	// The lost turn's tokens come from the record as a lower bound, not nothing.
	lost := turnUsage(t, f, view.ObjectiveID, run.TurnID)
	if len(lost) != 1 || lost[0].Coverage != observability.UsageCoveragePartial || lost[0].Model != lostModel ||
		got(lost[0].UncachedInput) != 15218 || got(lost[0].CacheRead) != 125568 || got(lost[0].Output) != 922 {
		t.Fatalf("lost turn usage = %+v, want the record's total as PARTIAL (15218 uncached, 125568 cached, 922 out)", lost)
	}

	// The retry reports the thread's total; its own share excludes the lost turn.
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n"}, codexTotal(297076, 262016, 1672)))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, execfixture.Passed(""), nil))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)
	retry := ""
	for _, turn := range listTurns(t, f, view.ObjectiveID) {
		if turn.TurnID != run.TurnID && len(turn.Usage) == 1 && turn.Usage[0].Provider == string(agent.Codex) {
			retry = turn.TurnID
		}
	}
	share := turnUsage(t, f, view.ObjectiveID, retry)
	if len(share) != 1 || got(share[0].CacheRead) != 262016-125568 || got(share[0].Output) != 1672-922 || got(share[0].UncachedInput) != (297076-262016)-15218 {
		t.Fatalf("retry usage = %+v, want the thread total minus the lost turn's", share)
	}

	// A second restart reads nothing again and adds nothing.
	f.Restart(t)
	again := f.View(t)
	if len(again.Commands) != len(view.Commands) || again.Runs[0].CommandsReconciled != 1 {
		t.Fatalf("a second restart changed the evidence: %d commands, %d recovered", len(again.Commands), again.Runs[0].CommandsReconciled)
	}
}

// A record that shows no stop may hold commands the lost turn ran later, and a
// missing record proves nothing: neither is called complete.
func TestRestartNeverCallsAnUnreadableCodexTurnComplete(t *testing.T) {
	cases := map[string]struct {
		record func(thread string, now time.Time) string
		want   string
	}{
		"no stop recorded": {
			record: func(_ string, now time.Time) string {
				return rolloutLine(t, now, "event_msg", map[string]any{"type": "task_started", "turn_id": "turn-1"}) +
					rolloutCommand(t, now, "c1", "go test ./...", 0, "ok")
			},
			want: agent.CommandTelemetryPartial,
		},
		"another run's turn": {
			record: func(_ string, now time.Time) string {
				old := now.Add(-time.Hour)
				return rolloutLine(t, old, "event_msg", map[string]any{"type": "task_started", "turn_id": "turn-0"}) +
					rolloutCommand(t, old, "c0", "git log", 0, "an earlier turn") +
					rolloutLine(t, old, "event_msg", map[string]any{"type": "turn_aborted", "turn_id": "turn-0"})
			},
			want: agent.CommandTelemetryUnavailable,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			view, _ := recoveredCodexRun(t, t.TempDir(), tc.record)
			run := view.Runs[0]
			if run.CommandTelemetry != tc.want || run.CommandsReconciled != 0 || run.CommandTelemetryReason == "" {
				t.Fatalf("telemetry = %q (%s) with %d recovered, want %s and a reason", run.CommandTelemetry, run.CommandTelemetryReason, run.CommandsReconciled, tc.want)
			}
		})
	}
}

func got(v *int64) int64 {
	if v == nil {
		return -1
	}
	return *v
}

// codexTotal is a Codex turn report: the thread's running totals.
func codexTotal(input, cached, output int64) agent.Usage {
	uncached, cacheRead, cacheWrite, out := input-cached, cached, int64(0), output
	return agent.Usage{
		Provider:             agent.Codex,
		Model:                lostModel,
		SessionCumulative:    true,
		UncachedInput:        &uncached,
		CacheRead:            &cacheRead,
		CacheWrite:           &cacheWrite,
		Output:               &out,
		NormalizationVersion: agent.NormalizationVersion,
		Raw:                  json.RawMessage("{}"),
	}
}

func listTurns(t *testing.T, f *execfixture.Fixture, objectiveID string) []runtimeapi.TurnSummary {
	t.Helper()
	turns, err := f.DB.ListTurns(context.Background(), objectiveID, 20)
	if err != nil {
		t.Fatal(err)
	}
	return turns
}

func turnUsage(t *testing.T, f *execfixture.Fixture, objectiveID, turnID string) []observabilityapi.TurnUsageSummary {
	t.Helper()
	for _, turn := range listTurns(t, f, objectiveID) {
		if turn.TurnID == turnID {
			return turn.Usage
		}
	}
	t.Fatalf("turn %q not found", turnID)
	return nil
}
