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

func spec() TurnSpec {
	return TurnSpec{
		Binary:       Binary{Kind: Codex, Path: "/opt/codex"},
		Workdir:      "/repo/worktree",
		Prompt:       "Read your objective",
		Instructions: "Global and role fundamentals",
		MCPURL:       "http://127.0.0.1:42123/mcp",
		Token:        "secret-turn-token",
	}
}
func TestCodexArgsPreserveNativeHarness(t *testing.T) {
	s := spec()
	args, err := CodexArgs(s)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, forbidden := range []string{s.Token, "ignore-user-config", "--disable", "--tools", "bypass", "danger-full-access", "--last"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("unexpected %s in args", forbidden)
		}
	}
	for _, required := range []string{"workspace-write", "developer_instructions=", "bearer_token_env_var=\"AE_TOKEN\"", "default_tools_approval_mode=\"approve\""} {
		if !strings.Contains(joined, required) {
			t.Fatalf("missing %s", required)
		}
	}
	s.NativeSessionID = "native-id"
	args, err = CodexArgs(s)
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(args, " ")
	if !strings.Contains(joined, "resume native-id") || strings.Contains(joined, "developer_instructions") {
		t.Fatal(joined)
	}
}
func TestCodexEffortIsExplicitAndValidated(t *testing.T) {
	s := spec()
	s.Effort = "xhigh"
	args, err := CodexArgs(s)
	if err != nil || !strings.Contains(strings.Join(args, " "), `model_reasoning_effort="xhigh"`) {
		t.Fatalf("effort omitted: %v %v", args, err)
	}
	s.Effort = "high;unsafe"
	if _, err := CodexArgs(s); err == nil {
		t.Fatal("unsafe Codex effort accepted")
	}
}

func TestCodexArgsIncludeAdditionalDirectoriesBeforeResume(t *testing.T) {
	s := spec()
	s.NativeSessionID, s.AddDirs = "native-id", []string{"/repo/second"}
	args, err := CodexArgs(s)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--add-dir /repo/second") || strings.Index(joined, "--add-dir") > strings.Index(joined, "resume") {
		t.Fatal(joined)
	}
	s.AddDirs = []string{"relative"}
	if _, err := CodexArgs(s); err == nil {
		t.Fatal("relative directory accepted")
	}
}
func TestCodexRejectsUnsafeLaunchInputs(t *testing.T) {
	for _, change := range []func(*TurnSpec){func(s *TurnSpec) { s.MCPURL = "https://remote.example/mcp" }, func(s *TurnSpec) { s.MCPURL = "http://127.0.0.1:4112/mcp?token=x" }, func(s *TurnSpec) { s.Workdir = "relative" }, func(s *TurnSpec) { s.NativeSessionID = "--last" }, func(s *TurnSpec) { s.Token = "" }} {
		s := spec()
		change(&s)
		if _, err := CodexArgs(s); err == nil {
			t.Fatal("unsafe launch accepted")
		}
	}
}
func TestCodexUsageNormalizationAndReplay(t *testing.T) {
	s := codexStream{}
	s.line([]byte(`{"type":"thread.started","thread_id":"native"}`))
	event := []byte(`{"type":"turn.completed","usage":{"input_tokens":100,"cached_input_tokens":70,"cache_write_input_tokens":0,"output_tokens":9,"reasoning_output_tokens":4}}`)
	s.line(event)
	s.line(event)
	r, err := s.finish(0, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Usage) != 1 || !r.Usage[0].SessionCumulative || *r.Usage[0].UncachedInput != 30 || *r.Usage[0].CacheRead != 70 || *r.Usage[0].Output != 9 || r.Usage[0].CostUSDEstimate != nil {
		t.Fatalf("usage %+v", r.Usage)
	}
}
func TestCodexFailureClassification(t *testing.T) {
	const refused = `{"type":"item.completed","item":{"type":"mcp_tool_call","server":"agentic_engineering","status":"failed","error":{"message":"approval required"}}}`
	const accepted = `{"type":"item.completed","item":{"type":"mcp_tool_call","server":"agentic_engineering","status":"completed"}}`
	for _, tc := range []struct {
		name     string
		lines    []string
		failures int
		failed   bool
	}{
		{
			"every collaboration call refused",
			[]string{refused, `{"type":"turn.completed"}`},
			1,
			true,
		},
		{
			"recovered collaboration call",
			[]string{refused, accepted, `{"type":"turn.completed"}`},
			1,
			false,
		},
		{
			"red native test run",
			[]string{`{"type":"item.completed","item":{"type":"command_execution","status":"failed","exit_code":1}}`, `{"type":"turn.completed"}`},
			0,
			false,
		},
		{
			"other MCP server failure",
			[]string{`{"type":"item.completed","item":{"type":"mcp_tool_call","server":"user","status":"failed"}}`, `{"type":"turn.completed"}`},
			0,
			false,
		},
		{
			"recoverable error event",
			[]string{`{"type":"error","message":"retrying"}`, `{"type":"turn.completed"}`},
			0,
			false,
		},
		{
			"failed turn",
			[]string{`{"type":"turn.failed","error":{"message":"model overloaded"}}`},
			0,
			true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := codexStream{}
			s.line([]byte(`{"type":"thread.started","thread_id":"native"}`))
			for _, line := range tc.lines {
				s.line([]byte(line))
			}
			r, err := s.finish(0, false, nil)
			if (err != nil) != tc.failed || (r.NativeError != "") != tc.failed || r.ToolFailures != tc.failures {
				t.Fatalf("result %+v, error %v", r, err)
			}
		})
	}
}
func TestCodexUnknownAndMalformedUsage(t *testing.T) {
	u, err := codexUsage(json.RawMessage(`{"input_tokens":100}`))
	if err != nil || u.UncachedInput != nil || u.CacheRead != nil || u.Output != nil {
		t.Fatalf("unknown became zero: %+v %v", u, err)
	}
	for _, bad := range []string{`{"input_tokens":-1}`, `{"input_tokens":3,"cached_input_tokens":4}`, `{"output_tokens":1.5}`, `{"output_tokens":"3"}`, `null`} {
		if _, err := codexUsage(json.RawMessage(bad)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}
func TestCodexRedactsTokenAndChecksIdentity(t *testing.T) {
	var events []Event
	s := codexStream{token: "private-token", emit: func(e Event) { events = append(events, e) }}
	s.result.NativeSessionID = "expected"
	s.line([]byte(`{"type":"thread.started","thread_id":"other"}`))
	s.line([]byte(`{"type":"item.completed","item":{"type":"agent_message","text":"private-token"}}`))
	s.line([]byte(`{"type":"turn.completed"}`))
	if _, err := s.finish(0, false, nil); err == nil {
		t.Fatal("mismatched session accepted")
	}
	for _, e := range events {
		if strings.Contains(string(e.Raw), "private-token") {
			t.Fatal("token persisted")
		}
	}
	if strings.Contains(s.result.FinalText, "private-token") {
		t.Fatal("token in final text")
	}
}
func TestCodexRequiresTerminalEvidence(t *testing.T) {
	s := codexStream{}
	s.line([]byte(`{"type":"thread.started","thread_id":"native"}`))
	if _, err := s.finish(0, false, nil); err == nil {
		t.Fatal("exit alone accepted")
	}
	s.line([]byte(`{"type":"turn.completed","usage":{"output_tokens":1}}`))
	s.line([]byte(`{"type":"turn.completed","usage":{"output_tokens":2}}`))
	if _, err := s.finish(0, false, nil); err == nil {
		t.Fatal("conflicting usage accepted")
	}
}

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
	s := &codexStream{
		emit:    func(e Event) { *events = append(*events, e) },
		homes:   []string{home},
		started: started,
	}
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

func rolloutTokens(at time.Time, input, cached, output int64) string {
	return rolloutRecord(at, "event_msg", map[string]any{"type": "token_count", "info": map[string]any{"total_token_usage": map[string]any{
		"input_tokens": input, "cached_input_tokens": cached, "cache_write_input_tokens": 0, "output_tokens": output, "reasoning_output_tokens": 0}}})
}

// A stopped turn never reaches its terminal report, but Codex recorded the
// thread's running total after each request: the turn keeps those tokens as a
// lower bound instead of reporting none.
func TestInterruptedTurnKeepsTheTokensCodexRecorded(t *testing.T) {
	start := time.Date(2026, 12, 9, 16, 50, 22, 0, time.UTC)
	record := rolloutTurnStart(start.Add(-time.Hour), "turn-0") +
		rolloutTokens(start.Add(-time.Hour), 9000, 8000, 100) + // an earlier turn's total
		rolloutTurnEnd(start.Add(-time.Hour), "task_complete", "turn-0") +
		rolloutTurnStart(start.Add(2*time.Second), "turn-1") +
		rolloutRecord(start.Add(2*time.Second), "turn_context", map[string]any{"turn_id": "turn-1", "model": "gpt-test", "effort": "low"}) +
		rolloutTokens(start.Add(10*time.Second), 20000, 15000, 300) +
		rolloutTokens(start.Add(20*time.Second), 30000, 24000, 450) +
		rolloutTurnEnd(start.Add(25*time.Second), "turn_aborted", "turn-1")
	s, _ := stoppedStream(t, homeWithRecord(t, record), start)
	result, _ := s.finish(0, true, nil)
	if len(result.Usage) != 1 {
		t.Fatalf("usage = %+v, want the recorded total", result.Usage)
	}
	u := result.Usage[0]
	if !u.Partial || !u.SessionCumulative || u.Model != "gpt-test" || u.Provider != Codex ||
		*u.UncachedInput != 6000 || *u.CacheRead != 24000 || *u.Output != 450 {
		t.Fatalf("usage = %+v, want the latest total of the stopped turn as a partial session total", u)
	}
}

// The record's total is attributed only to the turn it belongs to: a stop before
// Codex wrote the new turn leaves an earlier turn's total as the latest, and
// that is not this run's usage. A turn that completed keeps its own report.
func TestInterruptedUsageIsNotTakenFromAnotherTurnOrACompletedOne(t *testing.T) {
	start := time.Date(2026, 12, 9, 16, 50, 22, 0, time.UTC)
	earlier := rolloutTurnStart(start.Add(-time.Hour), "turn-0") +
		rolloutTokens(start.Add(-time.Hour), 9000, 8000, 100) +
		rolloutTurnEnd(start.Add(-time.Hour), "task_complete", "turn-0")
	s, _ := stoppedStream(t, homeWithRecord(t, earlier), start)
	if result, _ := s.finish(0, true, nil); len(result.Usage) != 0 {
		t.Fatalf("usage = %+v, want none from a turn this run did not start", result.Usage)
	}

	stream := rolloutTurnStart(start.Add(time.Second), "turn-1") + rolloutTokens(start.Add(5*time.Second), 20000, 15000, 300)
	done := &codexStream{homes: []string{homeWithRecord(t, stream)}, started: start}
	done.line([]byte(`{"type":"thread.started","thread_id":"` + interruptThread + `"}`))
	done.line([]byte(`{"type":"turn.completed","usage":{"input_tokens":1000,"cached_input_tokens":500,"output_tokens":10}}`))
	result, _ := done.finish(0, false, nil)
	if len(result.Usage) != 1 || result.Usage[0].Partial || *result.Usage[0].Output != 10 {
		t.Fatalf("usage = %+v, want the completed turn's own report untouched", result.Usage)
	}
}
