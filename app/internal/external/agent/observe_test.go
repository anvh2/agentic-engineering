package agent

import (
	"encoding/json"
	"testing"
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

// Claude reports no exit code when a command succeeds, Codex reports zero. Both
// must count as success, and nothing else may.
func TestObservedCommandSuccess(t *testing.T) {
	cases := []struct {
		name string
		kind Kind
		raw  []string
		want bool
	}{
		{name: "codex exit zero", kind: Codex, want: true, raw: []string{
			`{"type":"item.completed","item":{"type":"command_execution","command":"go test","status":"completed","exit_code":0}}`}},
		{name: "codex nonzero exit", kind: Codex, raw: []string{
			`{"type":"item.completed","item":{"type":"command_execution","command":"go test","status":"completed","exit_code":1}}`}},
		{name: "codex without exit code", kind: Codex, raw: []string{
			`{"type":"item.completed","item":{"type":"command_execution","command":"go test","status":"completed"}}`}},
		{name: "claude success", kind: Claude, want: true, raw: []string{
			`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"Bash","input":{"command":"go test"}}]}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"1","content":"ok"}]}}`}},
		{name: "claude failure", kind: Claude, raw: []string{
			`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"Bash","input":{"command":"go test"}}]}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"1","content":"Exit code 1","is_error":true}]}}`}},
		{name: "claude background", kind: Claude, raw: []string{
			`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"Bash","input":{"command":"go test","run_in_background":true}}]}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"1","content":"started"}]}}`}},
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
