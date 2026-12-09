package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const interruptThread = "01a25bb6-975c-7cd2-b53e-1a866400aaf3"

// rolloutRecord builds one rollout line.
func rolloutRecord(at time.Time, kind string, payload map[string]any) string {
	line, err := json.Marshal(map[string]any{"timestamp": at.UTC().Format(time.RFC3339Nano), "type": kind, "payload": payload})
	if err != nil {
		panic(err)
	}
	return string(line) + "\n"
}

func rolloutTurnStart(at time.Time, id string) string {
	return rolloutRecord(at, "event_msg", map[string]any{"type": "task_started", "turn_id": id, "root_turn_id": id})
}

func rolloutTurnEnd(at time.Time, kind, id string) string {
	return rolloutRecord(at, "event_msg", map[string]any{"type": kind, "turn_id": id, "root_turn_id": id})
}

// rolloutShell is one exec call running a single shell command, with its result
// unless the call was still in flight.
func rolloutShell(at time.Time, id, command string, exit int, output string, finished bool) string {
	script := fmt.Sprintf("text(await tools.exec_command({cmd:%q,\"max_output_tokens\":1000}));", command)
	out := rolloutRecord(at, "response_item", map[string]any{"type": "custom_tool_call", "name": "exec", "call_id": id, "input": script})
	if !finished {
		return out
	}
	result, _ := json.Marshal(map[string]any{"exit_code": exit, "output": output})
	parts := []map[string]string{{"type": "input_text", "text": "Script completed"}, {"type": "input_text", "text": string(result)}}
	return out + rolloutRecord(at, "response_item", map[string]any{"type": "custom_tool_call_output", "call_id": id, "output": parts})
}

func homeWithRecord(t *testing.T, record string) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", "2026", "12", "09")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rollout-2026-12-09T23-50-22-"+interruptThread+".jsonl"), []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

// reconciled counts the events that carry a command recovered from the record.
func reconciled(events []Event) int {
	n := 0
	for _, e := range events {
		if e.Type == EventCommandReconciled {
			n++
		}
	}
	return n
}

const indexLock = "fatal: Unable to create '.git/worktrees/x/index.lock': Operation not permitted"

// stoppedStream is a Codex exec stream the owner stopped after it streamed one
// command, with the run having begun at started.
func stoppedStream(t *testing.T, home string, started time.Time) (*codexStream, *[]Event) {
	t.Helper()
	events := &[]Event{}
	s := &codexStream{emit: func(e Event) { *events = append(*events, e) }, homes: []string{home}, started: started}
	s.line([]byte(`{"type":"thread.started","thread_id":"` + interruptThread + `"}`))
	s.line([]byte(`{"type":"item.completed","item":{"type":"command_execution","command":"/bin/zsh -lc 'git status --short'","exit_code":0,"status":"completed"}}`))
	return s, events
}

// A stopped turn's failed commands are in Codex's record, not in the stream: the
// BM-3 run lost its git add and git commit refusals to a Stop followed by Retry.
func TestInterruptedTurnRecoversTheCommandsRunBeforeTheStop(t *testing.T) {
	start := time.Date(2026, 12, 9, 16, 50, 22, 0, time.UTC)
	record := rolloutTurnStart(start.Add(-time.Hour), "turn-0") +
		rolloutShell(start.Add(-time.Hour), "old", "git log", 0, "an earlier turn", true) +
		rolloutTurnEnd(start.Add(-time.Hour), "task_complete", "turn-0") +
		rolloutTurnStart(start.Add(2*time.Second), "turn-1") +
		rolloutShell(start.Add(10*time.Second), "c1", "git status --short", 0, "", true) +
		rolloutShell(start.Add(20*time.Second), "c2", "git add -- scratch.txt", 128, indexLock, true) +
		rolloutShell(start.Add(21*time.Second), "c3", "git commit -m probe", 128, indexLock, true) +
		rolloutTurnEnd(start.Add(25*time.Second), "turn_aborted", "turn-1")
	s, events := stoppedStream(t, homeWithRecord(t, record), start)
	result, err := s.finish(0, true, nil)
	if err == nil || !result.Interrupted {
		t.Fatalf("finish = %+v, %v, want an interrupted turn", result, err)
	}
	if result.CommandTelemetry != CommandTelemetryReconciled || result.CommandsReconciled != 2 {
		t.Fatalf("telemetry = %s with %d recovered, want RECONCILED with the 2 refused git commands", result.CommandTelemetry, result.CommandsReconciled)
	}
	observer := NewObserver(Codex)
	var failed []Observation
	for _, event := range *events {
		for _, o := range observer.Observe(event) {
			if o.Kind == ObservedCommand && o.Failed {
				failed = append(failed, o)
			}
		}
	}
	if len(failed) != 2 || !strings.HasPrefix(failed[0].Command, "git add") || !strings.HasPrefix(failed[1].Command, "git commit") {
		t.Fatalf("failed commands = %+v, want the refused git add then git commit", failed)
	}
	for _, o := range failed {
		if o.ExitCode == nil || *o.ExitCode != 128 || o.Source != CommandSourceRollout || !strings.Contains(o.Output, "index.lock") {
			t.Errorf("recovered %+v, want exit 128, the denial text and rollout provenance", o)
		}
	}
	for _, event := range *events {
		if strings.Contains(string(event.Raw), "an earlier turn") || strings.Contains(string(event.Raw), "git log") {
			t.Fatalf("a command of an earlier turn was attributed to the stopped run: %s", event.Raw)
		}
	}
}

func TestInterruptedTurnReportsACallStillInFlightAsPartial(t *testing.T) {
	start := time.Date(2026, 12, 9, 16, 50, 22, 0, time.UTC)
	record := rolloutTurnStart(start.Add(time.Second), "turn-1") +
		rolloutShell(start.Add(5*time.Second), "c2", "git add -- scratch.txt", 128, indexLock, true) +
		rolloutShell(start.Add(6*time.Second), "c3", "go test ./...", 0, "", false) +
		rolloutTurnEnd(start.Add(7*time.Second), "turn_aborted", "turn-1")
	s, events := stoppedStream(t, homeWithRecord(t, record), start)
	result, _ := s.finish(0, true, nil)
	if result.CommandTelemetry != CommandTelemetryPartial || result.CommandTelemetryReason == "" {
		t.Fatalf("telemetry = %s (%q), want PARTIAL: a command in flight at the stop has no recorded result", result.CommandTelemetry, result.CommandTelemetryReason)
	}
	if result.CommandsReconciled != 1 || reconciled(*events) != 1 {
		t.Fatalf("recovered %d commands, want only the finished add: a call with no recorded result is never invented", result.CommandsReconciled)
	}
	for _, event := range *events {
		if strings.Contains(string(event.Raw), "go test") {
			t.Fatalf("an unfinished command must not be reported: %s", event.Raw)
		}
	}
}

func TestInterruptedTurnIsNotAttributedAnEarlierTurnsCommands(t *testing.T) {
	start := time.Date(2026, 12, 9, 16, 50, 22, 0, time.UTC)
	for _, tc := range []struct{ name, record string }{
		{"the stop came before Codex wrote the new turn", rolloutTurnStart(start.Add(-time.Minute), "turn-0") +
			rolloutShell(start.Add(-50*time.Second), "c1", "git add -- other.txt", 128, indexLock, true) +
			rolloutTurnEnd(start.Add(-40*time.Second), "task_complete", "turn-0")},
		{"the latest aborted turn is from an earlier Stop", rolloutTurnStart(start.Add(-time.Minute), "turn-0") +
			rolloutShell(start.Add(-50*time.Second), "c1", "git add -- other.txt", 128, indexLock, true) +
			rolloutTurnEnd(start.Add(-40*time.Second), "turn_aborted", "turn-0")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, events := stoppedStream(t, homeWithRecord(t, tc.record), start)
			result, _ := s.finish(0, true, nil)
			if result.CommandTelemetry != CommandTelemetryUnavailable || result.CommandTelemetryReason == "" || result.CommandsReconciled != 0 {
				t.Fatalf("result = %+v, want UNAVAILABLE with a reason and nothing recovered", result)
			}
			if n := reconciled(*events); n != 0 {
				t.Fatalf("an earlier turn's command was emitted for the stopped run: %d reconciled events", n)
			}
		})
	}
}

// A turn that began after the run but whose record shows no stop (the process
// was killed before Codex wrote it) is attributed by time yet never complete.
func TestInterruptedTurnWithNoRecordedStopIsPartial(t *testing.T) {
	start := time.Date(2026, 12, 9, 16, 50, 22, 0, time.UTC)
	record := rolloutTurnStart(start.Add(time.Second), "turn-1") +
		rolloutShell(start.Add(5*time.Second), "c2", "git add -- scratch.txt", 128, indexLock, true)
	s, events := stoppedStream(t, homeWithRecord(t, record), start)
	result, _ := s.finish(0, true, nil)
	if result.CommandTelemetry != CommandTelemetryPartial || result.CommandTelemetryReason == "" || result.CommandsReconciled != 1 || reconciled(*events) != 1 {
		t.Fatalf("result = %+v, want PARTIAL with the finished add recovered", result)
	}
}

// Without a start time the record cannot be tied to the run.
func TestInterruptedTurnWithoutAStartTimeIsUnavailable(t *testing.T) {
	start := time.Date(2026, 12, 9, 16, 50, 22, 0, time.UTC)
	record := rolloutTurnStart(start, "turn-1") + rolloutShell(start, "c2", "git add x", 128, indexLock, true) + rolloutTurnEnd(start, "turn_aborted", "turn-1")
	s, _ := stoppedStream(t, homeWithRecord(t, record), time.Time{})
	if result, _ := s.finish(0, true, nil); result.CommandTelemetry != CommandTelemetryUnavailable {
		t.Fatalf("telemetry = %s, want UNAVAILABLE", result.CommandTelemetry)
	}
}

// A Retry resumes the same thread: the resumed turn reads only itself, so the
// stopped turn's commands are recovered once, by the stopped turn.
func TestResumedTurnAfterAStopDoesNotRepeatTheStoppedTurnsCommands(t *testing.T) {
	start := time.Date(2026, 12, 9, 16, 50, 22, 0, time.UTC)
	record := rolloutTurnStart(start, "turn-1") +
		rolloutShell(start, "c2", "git add -- scratch.txt", 128, indexLock, true) +
		rolloutTurnEnd(start, "turn_aborted", "turn-1") +
		rolloutTurnStart(start.Add(time.Minute), "turn-2") +
		rolloutShell(start.Add(time.Minute), "c4", "cat scratch.txt", 0, "x", true) +
		rolloutTurnEnd(start.Add(2*time.Minute), "task_complete", "turn-2")
	scan := scanRollout(strings.NewReader(record))
	if scan.Aborted || len(scan.Commands) != 1 || scan.Commands[0].Command != "cat scratch.txt" {
		t.Fatalf("scan = %+v, want only the resumed turn, not aborted", scan)
	}
}

func TestInterruptedSessionTurnRecoversRefusedCommandsAndGuardsTheTurn(t *testing.T) {
	start := time.Date(2026, 12, 9, 16, 50, 22, 0, time.UTC)
	record := rolloutTurnStart(start.Add(time.Second), "turn-1") +
		rolloutShell(start.Add(5*time.Second), "c2", "git commit -m probe", 128, indexLock, true) +
		rolloutTurnEnd(start.Add(7*time.Second), "turn_aborted", "turn-1")
	var events []Event
	state := newCodexTurnState(interruptThread, func(e Event) { events = append(events, e) })
	state.started = start
	state.result.Interrupted = true
	state.reconcileCommands([]string{homeWithRecord(t, record)})
	if state.result.CommandTelemetry != CommandTelemetryReconciled || len(events) != 1 {
		t.Fatalf("telemetry = %s with %d events, want RECONCILED with the refused commit", state.result.CommandTelemetry, len(events))
	}
	// A lost turn (neither completed nor interrupted) is still not assessed.
	lost := newCodexTurnState(interruptThread, nil)
	lost.reconcileCommands([]string{homeWithRecord(t, record)})
	if lost.result.CommandTelemetry != "" {
		t.Fatalf("a lost turn must not claim a telemetry state, got %s", lost.result.CommandTelemetry)
	}
}
