package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func observe(o *Observer, lines ...string) []Observation {
	var out []Observation
	for _, line := range lines {
		out = append(out, o.Observe(Event{Raw: json.RawMessage(line)})...)
	}
	return out
}

func TestCodexObservations(t *testing.T) {
	got := observe(NewObserver(Codex),
		`{"type":"item.started","item":{"type":"command_execution","command":"go test ./..."}}`,
		`{"type":"item.completed","item":{"type":"command_execution","command":"go test ./...","exit_code":1,"status":"failed","aggregated_output":"FAIL"}}`,
		`{"type":"item.completed","item":{"type":"file_change","status":"completed","changes":[{"path":"/w/a.go"}]}}`,
		`{"type":"item.completed","item":{"type":"mcp_tool_call","server":"agentic_engineering","tool":"send_message","status":"completed"}}`,
		`{"type":"item.completed","item":{"type":"agent_message","text":"I ran every test"}}`)
	if len(got) != 4 {
		t.Fatalf("observations %+v", got)
	}
	if got[0].Kind != ObservedCommand || !got[0].Failed || *got[0].ExitCode != 1 || got[0].Output != "FAIL" {
		t.Fatalf("command %+v", got[0])
	}
	if got[1].Kind != ObservedEdit || got[1].Paths[0] != "/w/a.go" || got[2].Tool != "send_message" {
		t.Fatalf("edit and message %+v", got[1:])
	}
	if got[3].Kind != ObservedText || got[3].Output != "I ran every test" || got[3].ExitCode != nil {
		t.Fatalf("assistant text was not preserved as narrative: %+v", got[3])
	}
}

func TestClaudeObservationsSeparateRefusalsFromResults(t *testing.T) {
	use := func(id, command string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"` + id + `","name":"Bash","input":{"command":"` + command + `"}}]}}`
	}
	result := func(id string, isError bool, content string) string {
		flag := "false"
		if isError {
			flag = "true"
		}
		return `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","is_error":` + flag + `,"content":"` + content + `"}]}}`
	}
	got := observe(NewObserver(Claude),
		use("a", "npm test"), result("a", false, "pass"),
		use("b", "npm test"), result("b", true, "Exit code 2"),
		use("c", "npm test"), result("c", true, "This Bash command contains multiple operations. The following parts require approval"),
		`{"type":"user","message":{"content":"plain text"}}`,
		result("unknown", false, "ignored"))
	if len(got) != 3 {
		t.Fatalf("observations %+v", got)
	}
	if got[0].Failed || got[0].ExitCode != nil || got[0].Output != "pass" {
		t.Fatalf("success %+v", got[0])
	}
	if got[1].Kind != ObservedCommand || *got[1].ExitCode != 2 {
		t.Fatalf("failure %+v", got[1])
	}
	if got[2].Kind != ObservedDenied {
		t.Fatalf("a refused command never ran: %+v", got[2])
	}
}

func TestObservedCommandSuccess(t *testing.T) {
	cases := []struct {
		name string
		kind Kind
		raw  []string
		want bool
	}{
		{
			name: "codex exit zero",
			kind: Codex,
			want: true,
			raw: []string{
				`{"type":"item.completed","item":{"type":"command_execution","command":"go test","status":"completed","exit_code":0}}`},
		},
		{
			name: "codex nonzero exit",
			kind: Codex,
			raw: []string{
				`{"type":"item.completed","item":{"type":"command_execution","command":"go test","status":"completed","exit_code":1}}`},
		},
		{
			name: "codex without exit code",
			kind: Codex,
			raw: []string{
				`{"type":"item.completed","item":{"type":"command_execution","command":"go test","status":"completed"}}`},
		},
		{
			name: "claude success",
			kind: Claude,
			want: true,
			raw: []string{
				`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"Bash","input":{"command":"go test"}}]}}`,
				`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"1","content":"ok"}]}}`},
		},
		{
			name: "claude failure",
			kind: Claude,
			raw: []string{
				`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"Bash","input":{"command":"go test"}}]}}`,
				`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"1","content":"Exit code 1","is_error":true}]}}`},
		},
		{
			name: "claude background",
			kind: Claude,
			raw: []string{
				`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"Bash","input":{"command":"go test","run_in_background":true}}]}}`,
				`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"1","content":"started"}]}}`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observer := NewObserver(tc.kind)
			var observed []Observation
			for _, raw := range tc.raw {
				observed = append(observed, observer.Observe(Event{Raw: []byte(raw)})...)
			}
			if len(observed) != 1 || observed[0].Succeeded != tc.want {
				t.Fatalf("observations = %+v, want success %t", observed, tc.want)
			}
		})
	}
}

const aep12Thread = "01a25b50-7fdf-7d41-a0bc-61b4679deb67"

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
	s := &codexStream{
		emit:  func(e Event) { events = append(events, e) },
		homes: []string{codexHomeWithRollout(t)},
	}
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
	s, _ := aep12Stream(t, codexHomeWithRollout(t))
	result, err := s.finish(0, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Usage) != 1 || result.Usage[0].Model != "" {
		t.Fatalf("usage = %+v, want the model left unknown", result.Usage)
	}
}

func TestCheckEventDuration(t *testing.T) {
	now := time.Unix(100, 0)
	for _, tc := range []struct {
		kind  Kind
		start string
		end   string
	}{
		{kind: Codex, start: `{"type":"item.started","item":{"id":"check","type":"command_execution","command":"go test ./..."}}`, end: `{"type":"item.completed","item":{"id":"check","type":"command_execution","command":"go test ./...","exit_code":0}}`},
		{kind: Claude, start: `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"check","name":"Bash","input":{"command":"go test ./..."}}]}}`, end: `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"check","content":"ok"}]}}`},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			o := NewObserver(tc.kind)
			current := now
			o.now = func() time.Time { return current }
			if got := observe(o, tc.start); len(got) != 0 {
				t.Fatalf("start emitted result: %+v", got)
			}
			current = current.Add(10 * time.Second)
			got := observe(o, tc.end)
			if len(got) != 1 || got[0].DurationMillis == nil || *got[0].DurationMillis != 10000 {
				t.Fatalf("duration = %+v", got)
			}
		})
	}
}
