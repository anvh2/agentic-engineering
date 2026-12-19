package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return string(data)
}

func TestScanRolloutRecoversTheBatchedGitFailures(t *testing.T) {
	scan := scanRollout(strings.NewReader(readFixture(t, "codex-rollout-code-mode-batch.jsonl")))
	if !scan.Found || scan.Batches != 1 || scan.Unresolved != 0 || len(scan.Commands) != 3 {
		t.Fatalf("scan = %+v, want one resolved batch of three commands", scan)
	}
	for i, want := range []struct {
		command string
		exit    int
	}{
		{"printf '%s\\n' 'AEP-12 authorized throwaway Git sandbox probe.' > .aep-12-git-sandbox-probe.txt", 0},
		{"git add -- .aep-12-git-sandbox-probe.txt", 128},
		{"git -c core.hooksPath=/dev/null commit -m 'AEP-12 throwaway Git sandbox probe'", 128},
	} {
		got := scan.Commands[i]
		if got.Index != i || got.Size != 3 || !got.CommandKnown || got.Command != want.command {
			t.Errorf("command %d = %+v, want %q at index %d of 3", i, got, want.command, i)
		}
		if got.ExitCode == nil || *got.ExitCode != want.exit {
			t.Errorf("command %d exit = %v, want %d", i, got.ExitCode, want.exit)
		}
	}
	if !strings.Contains(scan.Commands[1].Output, "index.lock") || !strings.Contains(scan.Commands[2].Output, "Operation not permitted") {
		t.Errorf("denial text was lost: %q / %q", scan.Commands[1].Output, scan.Commands[2].Output)
	}
}

func TestMissingCommandsAddsOnlyWhatTheStreamDidNotReport(t *testing.T) {
	scan := scanRollout(strings.NewReader(readFixture(t, "codex-rollout-code-mode-batch.jsonl")))
	first := `/bin/zsh -lc "printf '%s\\n' 'AEP-12 authorized throwaway Git sandbox probe.' > .aep-12-git-sandbox-probe.txt"`
	for _, tc := range []struct {
		name     string
		streamed []string
		want     []string
	}{
		{"stream reported the first only", []string{first}, []string{"git add", "git -c core.hooksPath"}},
		{"stream reported nothing", nil, []string{"printf", "git add", "git -c core.hooksPath"}},
		{"a true replay is not doubled", []string{first, "git add -- .aep-12-git-sandbox-probe.txt", `/bin/zsh -lc "git -c core.hooksPath=/dev/null commit -m 'AEP-12 throwaway Git sandbox probe'"`}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			missing := MissingCommands(tc.streamed, scan)
			if len(missing) != len(tc.want) {
				t.Fatalf("missing %d commands, want %d: %+v", len(missing), len(tc.want), missing)
			}
			for i, prefix := range tc.want {
				if !strings.HasPrefix(missing[i].Command, prefix) {
					t.Errorf("missing[%d] = %q, want prefix %q", i, missing[i].Command, prefix)
				}
			}
		})
	}
}

func TestMissingCommandsKeepsARepeatedCommandAsOftenAsItRan(t *testing.T) {
	scan := RolloutScan{
		Found: true,
		Commands: []RolloutCommand{
			{CommandKnown: true, Command: "go test ./..."}, {CommandKnown: true, Command: "go test ./..."},
		},
	}
	if got := MissingCommands([]string{"go test ./..."}, scan); len(got) != 1 {
		t.Fatalf("a command run twice and streamed once leaves one missing, got %d", len(got))
	}
}

func rolloutWith(script, output string) string {
	call, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{
		"type": "custom_tool_call", "name": "exec", "call_id": "call_1", "input": script}})
	result, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{
		"type": "custom_tool_call_output", "call_id": "call_1", "output": json.RawMessage(output)}})
	return string(call) + "\n" + string(result) + "\n"
}

func TestScanRolloutNeverInventsCommandsItCannotMatch(t *testing.T) {
	banner := `{"type":"input_text","text":"Script completed"}`
	result := func(code int) string {
		return `{"type":"input_text","text":"{\"exit_code\":` + string(rune('0'+code)) + `,\"output\":\"\"}"}`
	}
	for _, tc := range []struct {
		name           string
		script, output string
		wantCommands   int
		wantUnresolved int
		wantKnown      bool
	}{
		{"a dynamic loop has more results than calls", `for (const c of list) text(await tools.exec_command({cmd:c}));`,
			"[" + banner + "," + result(0) + "," + result(1) + "," + result(2) + "]", 2, 1, false},
		{"a non-command tool is not reported as a command", `text(await tools.read_file({path:"a"})); text(await tools.exec_command({cmd:"ls"}));`,
			"[" + banner + ",{\"type\":\"input_text\",\"text\":\"\\\"contents\\\"\"}," + result(0) + "]", 1, 0, true},
		{"no readable results", `text(await tools.exec_command({cmd:"ls"}));`, `"plain string"`, 0, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scan := scanRollout(strings.NewReader(rolloutWith(tc.script, tc.output)))
			if len(scan.Commands) != tc.wantCommands || scan.Unresolved != tc.wantUnresolved {
				t.Fatalf("scan = %+v, want %d commands and %d unresolved", scan, tc.wantCommands, tc.wantUnresolved)
			}
			for _, command := range scan.Commands {
				if command.CommandKnown != tc.wantKnown {
					t.Errorf("CommandKnown = %v, want %v for %+v", command.CommandKnown, tc.wantKnown, command)
				}
				if !command.CommandKnown && command.Command != unresolvedCommand {
					t.Errorf("an unmatched command must carry the explicit marker, got %q", command.Command)
				}
			}
		})
	}
}

func TestFindCodexRolloutValidatesTheThreadAndStaysInsideTheHome(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", "2026", "12", "09")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const id = "01a25b50-7fdf-7d41-a0bc-61b4679deb67"
	want := filepath.Join(dir, "rollout-2026-12-09T21-58-52-"+id+".jsonl")
	if err := os.WriteFile(want, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := FindCodexRollout([]string{"", "relative/home", home}, id); !ok || got != want {
		t.Fatalf("FindCodexRollout = %q, %v; want %q", got, ok, want)
	}
	for _, bad := range []string{"", "../../etc/passwd", "a*b*c*d*e*f", id + "/../x", "short"} {
		if _, ok := FindCodexRollout([]string{home}, bad); ok {
			t.Errorf("thread id %q must be refused", bad)
		}
	}
	if _, ok := FindCodexRollout([]string{home}, "99999999-0000-0000-0000-000000000000"); ok {
		t.Error("an unknown thread must not match")
	}
}

func TestScanCodexRolloutReportsAMissingRecordAsUnavailable(t *testing.T) {
	scan := ScanCodexRollout([]string{t.TempDir()}, "01a25b50-7fdf-7d41-a0bc-61b4679deb67")
	if scan.Found || scan.Reason == "" {
		t.Fatalf("scan = %+v, want not found with a reason", scan)
	}
	if got := CommandTelemetryState(scan, 0); got != CommandTelemetryUnavailable {
		t.Fatalf("state = %s, want UNAVAILABLE: an absent record must never read as complete", got)
	}
}

func TestCommandTelemetryState(t *testing.T) {
	for _, tc := range []struct {
		name  string
		scan  RolloutScan
		added int
		want  string
	}{
		{"nothing missed", RolloutScan{Found: true}, 0, CommandTelemetryStream},
		{"commands recovered", RolloutScan{Found: true}, 2, CommandTelemetryReconciled},
		{"an unresolved batch outranks recovery", RolloutScan{Found: true, Unresolved: 1}, 2, CommandTelemetryPartial},
		{"no record", RolloutScan{}, 0, CommandTelemetryUnavailable},
	} {
		if got := CommandTelemetryState(tc.scan, tc.added); got != tc.want {
			t.Errorf("%s: state = %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestReadBoundedLineDropsAnOversizedRecord(t *testing.T) {
	huge := strings.Repeat("x", maxRolloutLine+10)
	scan := scanRollout(strings.NewReader(`{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec","call_id":"c","input":"` + huge + `"}}` + "\n"))
	if scan.Batches != 0 || len(scan.Commands) != 0 {
		t.Fatalf("an oversized record must be skipped, got %+v", scan)
	}
}

func TestScanRolloutReadsOnlyTheLatestTopLevelTurn(t *testing.T) {
	started := func(turn, root string) string {
		return `{"type":"event_msg","payload":{"type":"task_started","turn_id":"` + turn + `","root_turn_id":"` + root + `"}}` + "\n"
	}
	first := rolloutWith(`text(await tools.exec_command({cmd:"echo earlier"}));`, `[{"type":"input_text","text":"Script completed"},{"type":"input_text","text":"{\"exit_code\":0,\"output\":\"\"}"}]`)
	second := strings.ReplaceAll(rolloutWith(`text(await tools.exec_command({cmd:"echo latest"}));`, `[{"type":"input_text","text":"Script completed"},{"type":"input_text","text":"{\"exit_code\":0,\"output\":\"\"}"}]`), "call_1", "call_2")
	record := started("t1", "t1") + first + started("t2", "t2") + second + started("child", "t2")
	scan := scanRollout(strings.NewReader(record))
	if len(scan.Commands) != 1 || scan.Commands[0].Command != "echo latest" {
		t.Fatalf("scan = %+v, want only the latest turn's command (a child turn does not reset it)", scan.Commands)
	}
}

func commandPart(code int, output string) string {
	inner, _ := json.Marshal(map[string]any{"exit_code": code, "output": output})
	part, _ := json.Marshal(map[string]string{"type": "input_text", "text": string(inner)})
	return string(part)
}

func textPart(text string) string {
	part, _ := json.Marshal(map[string]string{"type": "input_text", "text": text})
	return string(part)
}

func TestScanRolloutAlignsAScriptThatPrintsSomethingThatIsNotAToolResult(t *testing.T) {
	script := `text(ALL_TOOLS.filter(x=>/update_task/.test(x.name)));` + "\n" +
		`text(await tools.exec_command({cmd:"sed -n '1,5p' a.md","max_output_tokens":10}));` + "\n" +
		`text(await tools.exec_command({cmd:"git add -- x","max_output_tokens":10}));`
	output := "[" + textPart("Script completed") + "," + textPart(`[{"name":"mcp__x"}]`) + "," + commandPart(0, "ok") + "," + commandPart(128, "index.lock denied") + "]"
	scan := scanRollout(strings.NewReader(rolloutWith(script, output)))
	if scan.Unresolved != 0 || len(scan.Commands) != 2 {
		t.Fatalf("scan = %+v, want two resolved commands", scan)
	}
	if got := scan.Commands[1]; !got.CommandKnown || got.Command != "git add -- x" || got.ExitCode == nil || *got.ExitCode != 128 {
		t.Fatalf("command = %+v, want the failed git add", got)
	}
}

func TestScanRolloutReadsPromiseAllSettledResults(t *testing.T) {
	script := "const results = await Promise.allSettled([\n" +
		`tools.exec_command({cmd:"codex --version","max_output_tokens":1000}),` + "\n" +
		`tools.exec_command({cmd:"git status --short","max_output_tokens":1000})` + "\n" +
		"]); results.forEach((r,i)=>text({i,result:r}));"
	settled := func(i, code int) string {
		inner, _ := json.Marshal(map[string]any{"i": i, "result": map[string]any{"status": "fulfilled", "value": map[string]any{"exit_code": code, "output": "x"}}})
		return textPart(string(inner))
	}
	output := "[" + textPart("Script completed") + "," + settled(0, 0) + "," + settled(1, 3) + "]"
	scan := scanRollout(strings.NewReader(rolloutWith(script, output)))
	if scan.Unresolved != 0 || len(scan.Commands) != 2 || scan.Commands[1].Command != "git status --short" || scan.Commands[1].ExitCode == nil || *scan.Commands[1].ExitCode != 3 {
		t.Fatalf("scan = %+v, want both commands resolved with their own exit status", scan)
	}
}

func TestScanRolloutNeverGivesAnUnreadableResultAnExitStatus(t *testing.T) {
	script := `text(await tools.exec_command({cmd:"make","max_output_tokens":10}));`
	output := "[" + textPart("Script completed") + "," + textPart("not json") + "]"
	scan := scanRollout(strings.NewReader(rolloutWith(script, output)))
	if len(scan.Commands) != 1 || scan.Commands[0].ExitCode != nil || scan.Commands[0].Command != "make" {
		t.Fatalf("scan = %+v, want the command kept and its exit status left unknown", scan)
	}
}

func TestScanRolloutUsesTheCommandAScriptPrintedBesideItsResult(t *testing.T) {
	script := `const cmds = ["codex --version","git status --short"];` + "\n" +
		`const results=await Promise.allSettled(cmds.map(cmd=>tools.exec_command({cmd,max_output_tokens:1500}))); results.forEach((r,i)=>text({command:cmds[i],result:r}));`
	settled := func(command string, code int) string {
		inner, _ := json.Marshal(map[string]any{"command": command, "result": map[string]any{"status": "fulfilled", "value": map[string]any{"exit_code": code, "output": ""}}})
		return textPart(string(inner))
	}
	output := "[" + textPart("Script completed") + "," + settled("codex --version", 0) + "," + settled("git status --short", 1) + "]"
	scan := scanRollout(strings.NewReader(rolloutWith(script, output)))
	if scan.Unresolved != 0 || len(scan.Commands) != 2 {
		t.Fatalf("scan = %+v, want both commands resolved", scan)
	}
	for i, want := range []string{"codex --version", "git status --short"} {
		if got := scan.Commands[i]; !got.CommandKnown || got.Command != want {
			t.Errorf("command %d = %+v, want %q known", i, got, want)
		}
	}
}

func TestScanRolloutKeepsTheReportedContextWindowOfTheLatestTurn(t *testing.T) {
	started := func(turn string) string {
		return `{"type":"event_msg","payload":{"type":"task_started","turn_id":"` + turn + `"}}` + "\n"
	}
	count := func(window string) string {
		return `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10,"cached_input_tokens":0,"output_tokens":1,"reasoning_output_tokens":0,"total_tokens":11}` + window + `}}}` + "\n"
	}
	scan := scanRollout(strings.NewReader(started("t1") + count(`,"model_context_window":258400`)))
	if scan.ContextWindow == nil || *scan.ContextWindow != 258400 {
		t.Fatalf("window = %v, want the reported 258400", scan.ContextWindow)
	}
	scan = scanRollout(strings.NewReader(started("t1") + count(`,"model_context_window":258400`) + started("t2") + count(``)))
	if scan.ContextWindow != nil {
		t.Fatalf("a turn that reported no window must not inherit one: %v", *scan.ContextWindow)
	}
	if usage := interruptedUsage(scanRollout(strings.NewReader(started("t1") + count(`,"model_context_window":258400`)))); usage == nil || usage.ContextWindow == nil || *usage.ContextWindow != 258400 {
		t.Fatalf("interrupted usage = %+v", usage)
	}
}
