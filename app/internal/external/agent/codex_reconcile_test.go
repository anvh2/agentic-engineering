package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const aep12Thread = "01a25b50-7fdf-7d41-a0bc-61b4679deb67"

// codexHomeWithRollout installs the sanitized AEP-12 rollout as the record of
// aep12Thread under a throwaway Codex home.
func codexHomeWithRollout(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", "2026", "12", "09")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := readFixture(t, "codex-rollout-code-mode-batch.jsonl")
	if err := os.WriteFile(filepath.Join(dir, "rollout-2026-12-09T21-58-52-"+aep12Thread+".jsonl"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

// The exact AEP-12 stream: the batched call surfaced as one command_execution
// carrying only the first command.
func aep12Stream(t *testing.T, home string) (*codexStream, []Event) {
	t.Helper()
	var events []Event
	s := &codexStream{token: "private-token", emit: func(e Event) { events = append(events, e) }}
	if home != "" {
		s.homes = []string{home}
	}
	for _, line := range []string{
		`{"type":"thread.started","thread_id":"` + aep12Thread + `"}`,
		`{"type":"item.completed","item":{"type":"command_execution","command":"/bin/zsh -lc \"printf '%s\\n' 'AEP-12 authorized throwaway Git sandbox probe.' > .aep-12-git-sandbox-probe.txt\"","exit_code":0,"status":"completed","aggregated_output":""}}`,
		`{"type":"turn.completed","usage":{"input_tokens":10,"cached_input_tokens":4,"output_tokens":2}}`,
	} {
		s.line([]byte(line))
	}
	return s, events
}

func TestCodexStreamRecoversTheBatchedGitFailuresOfAEP12(t *testing.T) {
	s, _ := aep12Stream(t, codexHomeWithRollout(t))
	var events []Event
	s.emit = func(e Event) { events = append(events, e) }
	result, err := s.finish(0, false, nil)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if result.CommandTelemetry != CommandTelemetryReconciled || result.CommandsReconciled != 2 {
		t.Fatalf("telemetry = %s with %d recovered, want RECONCILED with the 2 git commands", result.CommandTelemetry, result.CommandsReconciled)
	}
	observer := NewObserver(Codex)
	var observed []Observation
	for _, event := range events {
		observed = append(observed, observer.Observe(event)...)
	}
	if len(observed) != 2 {
		t.Fatalf("observed %d recovered commands, want 2: %+v", len(observed), observed)
	}
	for i, want := range []string{"git add -- .aep-12-git-sandbox-probe.txt", "git -c core.hooksPath=/dev/null commit"} {
		got := observed[i]
		if !strings.HasPrefix(got.Command, want) || got.Kind != ObservedCommand || !got.Failed || got.Succeeded {
			t.Errorf("observed[%d] = %+v, want a failed %q command", i, got, want)
		}
		if got.ExitCode == nil || *got.ExitCode != 128 {
			t.Errorf("observed[%d] exit = %v, want 128", i, got.ExitCode)
		}
		if got.Source != CommandSourceRollout || got.BatchSize != 3 || got.BatchIndex != i+1 {
			t.Errorf("observed[%d] provenance = %q %d/%d, want codex-rollout batch position %d of 3", i, got.Source, got.BatchIndex, got.BatchSize, i+1)
		}
	}
	if !strings.Contains(observed[0].Output, "index.lock") {
		t.Errorf("the denial text must reach evidence: %q", observed[0].Output)
	}
}

func TestCodexStreamReportsUnavailableTelemetryWhenTheRolloutIsMissing(t *testing.T) {
	s, _ := aep12Stream(t, t.TempDir())
	var events []Event
	s.emit = func(e Event) { events = append(events, e) }
	result, err := s.finish(0, false, nil)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if result.CommandTelemetry != CommandTelemetryUnavailable || result.CommandTelemetryReason == "" || result.CommandsReconciled != 0 {
		t.Fatalf("result = %+v, want UNAVAILABLE with a reason and nothing invented", result)
	}
	if len(events) != 0 {
		t.Fatalf("no command may be invented without a record, got %d events", len(events))
	}
}

func TestCodexStreamDoesNotCountAReplayedStreamTwice(t *testing.T) {
	var events []Event
	s := &codexStream{emit: func(e Event) { events = append(events, e) }, homes: []string{codexHomeWithRollout(t)}}
	s.line([]byte(`{"type":"thread.started","thread_id":"` + aep12Thread + `"}`))
	for _, command := range []string{
		`/bin/zsh -lc \"printf '%s\\n' 'AEP-12 authorized throwaway Git sandbox probe.' > .aep-12-git-sandbox-probe.txt\"`,
		`git add -- .aep-12-git-sandbox-probe.txt`,
		`/bin/zsh -lc \"git -c core.hooksPath=/dev/null commit -m 'AEP-12 throwaway Git sandbox probe'\"`,
	} {
		s.line([]byte(`{"type":"item.completed","item":{"type":"command_execution","command":"` + command + `","exit_code":128,"status":"failed"}}`))
	}
	s.line([]byte(`{"type":"turn.completed"}`))
	before := len(events)
	result, err := s.finish(0, false, nil)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if result.CommandTelemetry != CommandTelemetryStream || result.CommandsReconciled != 0 || len(events) != before {
		t.Fatalf("result = %+v with %d new events, want STREAM_COMPLETE and nothing added", result, len(events)-before)
	}
}

func TestCodexStreamClaimsNoTelemetryWhenTheRecordShowsNoInterruptedTurn(t *testing.T) {
	s := &codexStream{homes: []string{codexHomeWithRollout(t)}, started: time.Now()}
	s.line([]byte(`{"type":"thread.started","thread_id":"` + aep12Thread + `"}`))
	result, _ := s.finish(0, true, nil)
	if result.CommandTelemetry != CommandTelemetryUnavailable || result.CommandsReconciled != 0 {
		t.Fatalf("an interrupted turn the record does not show aborted is UNAVAILABLE, got %+v", result)
	}
}

func TestReconciledEventNeverCarriesTheTurnToken(t *testing.T) {
	home := codexHomeWithRollout(t)
	path, _ := FindCodexRollout([]string{home}, aep12Thread)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(data), "Operation not permitted", "Operation not permitted private-token")), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ := aep12Stream(t, home)
	var events []Event
	s.emit = func(e Event) { events = append(events, e) }
	if _, err := s.finish(0, false, nil); err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if strings.Contains(string(e.Raw), "private-token") {
			t.Fatalf("token reached a reconciled event: %s", e.Raw)
		}
	}
}

// The persistent app-server path reconciles the same way: a turn that
// completed without reporting the batched git commands recovers them.
func TestCodexTurnStateReconcilesBatchedCommandsOfACompletedTurn(t *testing.T) {
	var events []Event
	state := newCodexTurnState(aep12Thread, func(e Event) { events = append(events, e) })
	state.streamed = []string{`/bin/zsh -lc "printf '%s\\n' 'AEP-12 authorized throwaway Git sandbox probe.' > .aep-12-git-sandbox-probe.txt"`}
	state.completed = true
	state.reconcileCommands([]string{codexHomeWithRollout(t)})
	result := state.snapshot()
	if result.CommandTelemetry != CommandTelemetryReconciled || result.CommandsReconciled != 2 || len(events) != 2 {
		t.Fatalf("result = %+v with %d events, want RECONCILED with the 2 git commands", result, len(events))
	}
	observed := NewObserver(Codex).Observe(events[0])
	if len(observed) != 1 || observed[0].ExitCode == nil || *observed[0].ExitCode != 128 || observed[0].Source != CommandSourceRollout {
		t.Fatalf("observed = %+v, want the failed git add from the rollout", observed)
	}
}

func TestCodexTurnStateAttributesNothingToAnInterruptedTurnTheRecordDoesNotShowAborted(t *testing.T) {
	var events []Event
	state := newCodexTurnState(aep12Thread, func(e Event) { events = append(events, e) })
	state.completed = true
	state.result.Interrupted = true
	state.reconcileCommands([]string{codexHomeWithRollout(t)})
	if got := state.snapshot().CommandTelemetry; got != CommandTelemetryUnavailable || len(events) != 0 {
		t.Fatalf("telemetry = %q with %d events, want UNAVAILABLE and nothing attributed", got, len(events))
	}
}

// A Codex exec stream names no model or effort; the rollout's turn_context does.
func TestCodexStreamReportsTheModelAndEffortFromTheRollout(t *testing.T) {
	home := codexHomeWithRollout(t)
	path, _ := FindCodexRollout([]string{home}, aep12Thread)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	record := `{"type":"event_msg","payload":{"type":"task_started","turn_id":"t1","root_turn_id":"t1"}}` + "\n" +
		`{"type":"turn_context","payload":{"turn_id":"t1","root_turn_id":"t1","model":"gpt-6.1-sol","effort":"medium"}}` + "\n" + string(data)
	if err := os.WriteFile(path, []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ := aep12Stream(t, home)
	var events []Event
	s.emit = func(e Event) { events = append(events, e) }
	result, err := s.finish(0, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	var model, effort string
	for _, e := range events {
		if m, ok := ObservedModel(e); ok {
			model = m
		}
		if f, ok := ObservedEffort(e); ok {
			effort = f
		}
	}
	if model != "gpt-6.1-sol" || effort != "medium" {
		t.Fatalf("observed model %q effort %q, want the rollout's gpt-6.1-sol / medium", model, effort)
	}
	if len(result.Usage) != 1 || result.Usage[0].Model != "gpt-6.1-sol" {
		t.Fatalf("usage = %+v, want it attributed to the observed model", result.Usage)
	}
}

func TestCodexStreamNeverInventsAModelWhenTheRolloutNamesNone(t *testing.T) {
	s, _ := aep12Stream(t, codexHomeWithRollout(t)) // the fixture holds no turn_context
	result, err := s.finish(0, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Usage) != 1 || result.Usage[0].Model != "" {
		t.Fatalf("usage = %+v, want the model left unknown", result.Usage)
	}
}
