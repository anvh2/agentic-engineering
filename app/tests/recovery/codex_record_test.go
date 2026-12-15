package recovery_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func rolloutLine(t *testing.T, at time.Time, kind string, payload map[string]any) string {
	t.Helper()
	line, err := json.Marshal(map[string]any{"timestamp": at.UTC().Format(time.RFC3339Nano), "type": kind, "payload": payload})
	if err != nil {
		t.Fatal(err)
	}
	return string(line) + "\n"
}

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

var lostTotal = map[string]int64{
	"input_tokens": 140786, "cached_input_tokens": 125568, "cache_write_input_tokens": 0,
	"output_tokens": 922, "reasoning_output_tokens": 180,
}

func rolloutTokens(t *testing.T, at time.Time, total map[string]int64) string {
	t.Helper()
	return rolloutLine(t, at, "event_msg", map[string]any{"type": "token_count", "info": map[string]any{"total_token_usage": total}})
}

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

func recoveredCodexRun(t *testing.T, home string, record func(thread string, started time.Time) string) (executionapi.Execution, *execfixture.Fixture) {
	t.Helper()
	t.Setenv("CODEX_HOME", home)
	seed, point := crashApplication(t, models.HarnessCodex)
	writeCodexRecord(t, home, point.Session, record(point.Session, time.Now()))
	options, _ := crashAppOptions(models.HarnessCodex)
	f := execfixture.Open(t, seed, options)
	return f.View(t), f
}

func TestRestartRecoversTheCommandsALostCodexTurnRan(t *testing.T) {
	view, f := recoveredCodexRun(t, t.TempDir(), func(thread string, now time.Time) string {
		return rolloutLine(t, now, "event_msg", map[string]any{"type": "task_started", "turn_id": "turn-1"}) +
			rolloutLine(t, now, "turn_context", map[string]any{"turn_id": "turn-1", "model": lostModel, "effort": "medium"}) +
			rolloutCommand(t, now, "c1", "go test ./...", 0, "ok") +
			rolloutCommand(t, now, "c2", "git commit -m probe", 128, "index.lock: Operation not permitted") +
			rolloutTokens(t, now, lostTotal) +
			rolloutLine(t, now, "event_msg", map[string]any{"type": "turn_aborted", "turn_id": "turn-1", "reason": "interrupted"})
	})
	if len(view.Runs) != 1 {
		t.Fatalf("runs = %+v", view.Runs)
	}
	run := view.Runs[0]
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
	if !slices.ContainsFunc(f.Notes(t, f.IssueID), func(n execfixture.Note) bool {
		return strings.Contains(n.Text, "recovered from the Codex session record")
	}) {
		t.Fatalf("no telemetry note: %+v", f.Notes(t, f.IssueID))
	}

	lost := turnUsage(t, f, run.ID)
	if len(lost) != 1 || lost[0].Coverage != models.UsageCoveragePartial || lost[0].Model != lostModel ||
		got(lost[0].UncachedInput) != 15218 || got(lost[0].CacheRead) != 125568 || got(lost[0].Output) != 922 {
		t.Fatalf("lost turn usage = %+v, want the record's total as PARTIAL (15218 uncached, 125568 cached, 922 out)", lost)
	}

	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n"}, codexTotal(297076, 262016, 1672)))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed(""), nil))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	var retry int64
	for _, turn := range f.View(t).Runs {
		if turn.ID != run.ID && len(turn.Usage) == 1 && turn.Usage[0].Harness == models.HarnessCodex {
			retry = turn.ID
		}
	}
	share := turnUsage(t, f, retry)
	if len(share) != 1 || got(share[0].CacheRead) != 262016-125568 || got(share[0].Output) != 1672-922 || got(share[0].UncachedInput) != (297076-262016)-15218 {
		t.Fatalf("retry usage = %+v, want the thread total minus the lost turn's", share)
	}

	f.Restart(t)
	again := f.View(t)
	if len(again.Commands) != len(view.Commands) {
		t.Fatalf("a second restart changed the evidence: %d commands, was %d", len(again.Commands), len(view.Commands))
	}
}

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
			want: "command evidence is partial",
		},
		"another run's turn": {
			record: func(_ string, now time.Time) string {
				old := now.Add(-time.Hour)
				return rolloutLine(t, old, "event_msg", map[string]any{"type": "task_started", "turn_id": "turn-0"}) +
					rolloutCommand(t, old, "c0", "git log", 0, "an earlier turn") +
					rolloutLine(t, old, "event_msg", map[string]any{"type": "turn_aborted", "turn_id": "turn-0"})
			},
			want: "could not be checked against the Codex session record",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			view, f := recoveredCodexRun(t, t.TempDir(), tc.record)
			if !slices.ContainsFunc(f.Notes(t, f.IssueID), func(n execfixture.Note) bool { return strings.Contains(n.Text, tc.want) }) {
				t.Fatalf("no telemetry note containing %q: %+v", tc.want, f.Notes(t, f.IssueID))
			}
			for _, command := range view.Commands {
				if command.Source == agent.CommandSourceRollout {
					t.Fatalf("a command was recovered from an unreadable record: %+v", command)
				}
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

func turnUsage(t *testing.T, f *execfixture.Fixture, turnID int64) []models.Usage {
	t.Helper()
	for _, turn := range f.View(t).Runs {
		if turn.ID == turnID {
			return turn.Usage
		}
	}
	t.Fatalf("turn %d not found", turnID)
	return nil
}
