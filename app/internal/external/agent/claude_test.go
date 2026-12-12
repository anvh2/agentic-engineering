package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestClaudePerTurnCrashKeepsObservedRequests(t *testing.T) {
	h := newFakeClaude(t)
	result, err := (ClaudeAdapter{}).Run(context.Background(), h.spec("CRASH_WITH_USAGE"), nil)
	if err != nil || result.ExitCode != 3 {
		t.Fatalf("crashed turn: result=%+v err=%v", result, err)
	}
	assertCrashUsage(t, result)
}

// #125: every per-turn process is started for its turn, so a Claude Code 2.1.59
// report is the turn's whole usage.
func TestClaudePerTurnChargesTheInvocationsTotals(t *testing.T) {
	h := newFakeClaude(t)
	result, err := (ClaudeAdapter{}).Run(context.Background(), h.spec("INVOCATION"), nil)
	if err != nil || result.NativeError != "" {
		t.Fatalf("per-turn: result=%+v err=%v", result, err)
	}
	assertInvocationUsage(t, result)
}

func claudeFixture() TurnSpec {
	return TurnSpec{
		Binary:       Binary{Kind: Claude, Path: "/opt/claude"},
		Workdir:      "/repo/worktree",
		Prompt:       "Inspect the objective",
		NewSessionID: "00000000-0000-4000-8000-000000000001",
		Instructions: "Role: Reviewer",
		MCPURL:       "http://127.0.0.1:41001/mcp",
		Token:        "aet-private",
	}
}

func TestClaudeArgumentsPreserveNativePermissions(t *testing.T) {
	spec := claudeFixture()
	args, err := ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--session-id", "--append-system-prompt", "--mcp-config",
		"mcp__agentic_engineering__send_message", "mcp__agentic_engineering__get_objective"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, dangerous := range []string{spec.Token, "--dangerously-skip-permissions", "--strict-mcp-config", "--tools",
		"--permission-mode", "--settings"} {
		if strings.Contains(joined, dangerous) {
			t.Errorf("unsafe argument %s", dangerous)
		}
	}
	spec.NativeSessionID = spec.NewSessionID
	spec.NewSessionID = ""
	args, err = ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(args, " ")
	// Claude Code 2.1.59 keeps --append-system-prompt in the process, not the
	// transcript (AEP-08 Attempt 2: the bootstrap is absent from the session
	// file and the resumed prompt shrank by its size). A resume re-applies the
	// session's bootstrap exactly once, to the system prompt only.
	if !strings.Contains(joined, "--resume") || strings.Contains(joined, "--session-id") ||
		strings.Count(joined, "--append-system-prompt") != 1 {
		t.Fatalf("resume must re-apply the bootstrap once: %s", joined)
	}
	spec.Instructions, spec.SessionInstructions = "", "Role: Stored"
	args, err = ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	if joined = strings.Join(args, " "); !strings.Contains(joined, "--append-system-prompt Role: Stored") {
		t.Fatalf("resume must re-apply the stored session bootstrap: %s", joined)
	}
	spec.SessionInstructions = ""
	args, err = ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	if joined = strings.Join(args, " "); strings.Contains(joined, "--append-system-prompt") {
		t.Fatalf("a session without a bootstrap must not get one: %s", joined)
	}
}

func TestClaudeEffortIsExplicitAndValidated(t *testing.T) {
	spec := claudeFixture()
	spec.Effort = "high"
	args, err := ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil || !strings.Contains(strings.Join(args, " "), "--effort high") {
		t.Fatalf("effort omitted: %v %v", args, err)
	}
	spec.Effort = "xhigh"
	if _, err := ClaudeArgs(spec, "/tmp/mcp.json"); err == nil {
		t.Fatal("unsupported Claude effort accepted")
	}
}

func TestClaudeConfigUsesEnvironmentPlaceholder(t *testing.T) {
	spec := claudeFixture()
	dir := t.TempDir()
	path, err := writeClaudeMCPConfig(dir, spec.MCPURL, false)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), spec.Token) || !strings.Contains(string(raw), "${AE_TOKEN}") {
		t.Fatal("MCP config embedded credentials or lost env placeholder")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("config permissions: %v %v", info, err)
	}
	if filepath.Dir(path) != dir {
		t.Fatalf("config escaped directory: %s", path)
	}
	for _, rawURL := range []string{"https://external.example/mcp", "http://localhost:41001/mcp",
		"http://127.0.0.1:41001/mcp?token=leak", "http://127.0.0.1:41001/other"} {
		if _, err := writeClaudeMCPConfig(dir, rawURL, false); err == nil {
			t.Errorf("unsafe URL accepted: %q", rawURL)
		}
	}
}

func TestClaudeEvidenceAndUsage(t *testing.T) {
	spec := claudeFixture()
	var events []Event
	stream := &claudeStream{token: spec.Token, emit: func(e Event) { events = append(events, e) }}
	stream.line([]byte(`{"type":"system","subtype":"init","session_id":"00000000-0000-4000-8000-000000000001"}`))
	stream.line([]byte(`{"type":"result","subtype":"success","session_id":"00000000-0000-4000-8000-000000000001","result":"Reviewed","usage":{"input_tokens":2,"cache_read_input_tokens":50,"cache_creation_input_tokens":4,"output_tokens":9},"total_cost_usd":0.001}`))
	if !stream.completed || stream.result.FinalText != "Reviewed" || stream.result.NativeError != "" {
		t.Fatalf("incomplete Claude result: %+v", stream.result)
	}
	if len(stream.result.Usage) != 1 || *stream.result.Usage[0].UncachedInput != 2 ||
		*stream.result.Usage[0].CacheRead != 50 || *stream.result.Usage[0].Output != 9 {
		t.Fatalf("unexpected usage: %+v", stream.result.Usage)
	}
	if len(events) != 2 || !json.Valid(events[1].Raw) {
		t.Fatalf("raw evidence missing: %+v", events)
	}
	stream.line([]byte(`{"type":"result","subtype":"success","session_id":"00000000-0000-4000-8000-000000000001"}`))
	if stream.result.NativeError != "duplicate Claude terminal event" {
		t.Fatal("duplicate result accepted")
	}
}

func TestClaudeMalformedStreamDoesNotBecomeSuccess(t *testing.T) {
	for _, payload := range []string{
		`not json`,
		`{"type":"result","subtype":"error","session_id":"s","result":"failed"}`,
		`{"type":"result","subtype":"success","session_id":"s","usage":{"input_tokens":-1}}`,
	} {
		s := &claudeStream{}
		s.line([]byte(payload))
		if s.result.NativeError == "" {
			t.Errorf("payload accepted: %s", payload)
		}
	}
}

func TestClaudeAccessStaysInsideNativeSandbox(t *testing.T) {
	for _, tc := range []struct {
		access            Access
		sandbox, autoEdit bool
	}{
		{AccessNative, false, false},
		{AccessImplement, true, true},
		{AccessReview, true, false},
	} {
		spec := claudeFixture()
		spec.Access, spec.AddDirs = tc.access, []string{"/repo/second"}
		args, err := ClaudeArgs(spec, "/tmp/mcp.json")
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(args, " ")
		if strings.Contains(joined, `"sandbox":{"enabled":true`) != tc.sandbox ||
			strings.Contains(joined, "--permission-mode acceptEdits") != tc.autoEdit {
			t.Fatalf("access %q: %s", tc.access, joined)
		}
		if tc.sandbox && !strings.Contains(joined, `"allowUnsandboxedCommands":false`) {
			t.Fatalf("unsandboxed escape left open: %s", joined)
		}
		for _, bypass := range []string{"bypassPermissions", "--dangerously-skip-permissions"} {
			if strings.Contains(joined, bypass) {
				t.Fatalf("permission bypass: %s", joined)
			}
		}
		if !strings.Contains(joined, "--add-dir /repo/second") ||
			!strings.Contains(joined, "mcp__agentic_engineering__submit_review") {
			t.Fatalf("missing workspace or tool grant: %s", joined)
		}
	}
}

// D-03: the sandbox grants Bash write access to the runtime's build cache, and
// to nothing else beyond its defaults; the escape hatch stays closed.
func TestClaudeSandboxGrantsOnlyTheBuildCache(t *testing.T) {
	cache := "/private/var/folders/x/T/ae-native-cache/ses_1"
	for _, access := range []Access{AccessImplement, AccessReview} {
		spec := claudeFixture()
		spec.Access, spec.CacheDirectory = access, cache
		args, err := ClaudeArgs(spec, "/tmp/mcp.json")
		if err != nil {
			t.Fatal(err)
		}
		i := slices.Index(args, "--settings")
		if i < 0 || i+1 >= len(args) {
			t.Fatalf("access %q: no sandbox settings: %v", access, args)
		}
		var settings claudeSettings
		if err := json.Unmarshal([]byte(args[i+1]), &settings); err != nil {
			t.Fatal(err)
		}
		s := settings.Sandbox
		if !s.Enabled || s.AllowUnsandboxedCommands || s.Filesystem == nil || !slices.Equal(s.Filesystem.AllowWrite, []string{cache}) {
			t.Fatalf("access %q: sandbox settings %s", access, args[i+1])
		}
	}
	spec := claudeFixture()
	spec.Access, spec.CacheDirectory = AccessNative, cache
	args, err := ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil || slices.Contains(args, "--settings") {
		t.Fatalf("native access must keep the owner's own settings: %v %v", args, err)
	}
	for _, bad := range []string{"relative/cache", "/", "/tmp/../etc"} {
		spec := claudeFixture()
		spec.Access, spec.CacheDirectory = AccessImplement, bad
		if _, err := ClaudeArgs(spec, "/tmp/mcp.json"); err == nil {
			t.Fatalf("cache directory %q accepted", bad)
		}
	}
}

func TestClaudeModelUsageIsInvocationScoped(t *testing.T) {
	s := &claudeStream{resumed: true}
	s.line([]byte(`{"type":"result","subtype":"success","session_id":"s","total_cost_usd":0.5,"usage":{"input_tokens":1},` +
		`"modelUsage":{"model-b":{"inputTokens":3,"outputTokens":4,"cacheReadInputTokens":5,"cacheCreationInputTokens":6,"costUSD":0.2},` +
		`"model-a":{"inputTokens":1,"outputTokens":2,"costUSD":0.1}}}`))
	if s.result.NativeError != "" || len(s.result.Usage) != 2 {
		t.Fatalf("usage %+v", s.result)
	}
	first := s.result.Usage[0]
	if first.Model != "model-a" || first.SessionCumulative || *first.CostUSDEstimate != 0.1 || first.CacheRead != nil {
		t.Fatalf("model usage %+v", first)
	}
	fallback := &claudeStream{resumed: true}
	fallback.line([]byte(`{"type":"result","subtype":"success","session_id":"s","total_cost_usd":0.5,"usage":{"input_tokens":1}}`))
	if usage := fallback.result.Usage; len(usage) != 1 || usage[0].CostUSDEstimate == nil || usage[0].SessionCumulative {
		t.Fatalf("a session cost must not be attributed to a resumed turn: %+v", usage)
	}
}

// D-18, replayed from native execution NT1-01 (Claude Code 2.1.329): turn k23h
// created the session; turn q4o7 resumed it with --resume. q4o7's terminal
// usage equals its own four requests, but its modelUsage and total cost also
// contain k23h's, which the app recorded twice.
func TestClaudeResumedSessionTotalsAreRecognised(t *testing.T) {
	request := func(id string, input, read, write int) string {
		return fmt.Sprintf(`{"type":"assistant","parent_tool_use_id":null,"session_id":"s","message":{"id":%q,"usage":{"input_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d,"output_tokens":1}}}`, id, input, read, write)
	}
	// k23h: nine requests summing to 18 / 438,345 / 46,351, condensed to two.
	created := &claudeStream{}
	created.line([]byte(request("m1", 10, 200000, 40000)))
	created.line([]byte(request("m2", 8, 238345, 6351)))
	created.line([]byte(`{"type":"result","subtype":"success","session_id":"s","total_cost_usd":0.01553545,` +
		`"usage":{"input_tokens":18,"cache_read_input_tokens":438345,"cache_creation_input_tokens":46351,"output_tokens":3760},` +
		`"modelUsage":{"claude-haiku-5-5":{"inputTokens":18,"cacheReadInputTokens":438345,"cacheCreationInputTokens":46351,"outputTokens":3760,"costUSD":0.01553545}}}`))
	first := created.result.Usage
	if len(first) != 1 || !first[0].SessionCumulative || !first[0].SessionStart || first[0].Turn != nil ||
		first[0].PeakContext == nil || *first[0].PeakContext != 8+238345+6351 {
		t.Fatalf("session-creating turn: %+v", first)
	}

	// q4o7: four requests summing to 8 / 241,414 / 9,320; output 2,612.
	resumed := &claudeStream{resumed: true}
	resumed.line([]byte(request("m3", 5, 120000, 9320)))
	resumed.line([]byte(request("m4", 3, 121414, 0)))
	resumed.line([]byte(`{"type":"result","subtype":"success","session_id":"s","total_cost_usd":0.02112039,` +
		`"usage":{"input_tokens":8,"cache_read_input_tokens":241414,"cache_creation_input_tokens":9320,"output_tokens":2612},` +
		`"modelUsage":{"claude-haiku-5-5":{"inputTokens":26,"cacheReadInputTokens":679759,"cacheCreationInputTokens":55671,"outputTokens":6372,"costUSD":0.02112039}}}`))
	second := resumed.result.Usage
	want := TurnTokens{UncachedInput: 8, CacheRead: 241414, CacheWrite: 9320, Output: 2612}
	if len(second) != 1 || !second[0].SessionCumulative || second[0].SessionStart || second[0].Turn == nil || *second[0].Turn != want {
		t.Fatalf("resumed turn: %+v turn=%+v", second, second[0].Turn)
	}

	// A resumed turn whose modelUsage is its own stays as it was.
	own := &claudeStream{resumed: true}
	own.line([]byte(request("m5", 2, 100, 0)))
	own.line([]byte(`{"type":"result","subtype":"success","session_id":"s","usage":{"input_tokens":2,"cache_read_input_tokens":100,"cache_creation_input_tokens":0,"output_tokens":5},` +
		`"modelUsage":{"m":{"inputTokens":2,"cacheReadInputTokens":100,"cacheCreationInputTokens":0,"outputTokens":5,"costUSD":0.001}}}`))
	if u := own.result.Usage; len(u) != 1 || u[0].SessionCumulative || u[0].Turn != nil {
		t.Fatalf("turn-scoped resumed report: %+v", u)
	}
}

func TestClaudeCollaborationOutageFailsTheTurn(t *testing.T) {
	call := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"mcp__agentic_engineering__get_objective","input":{}}]}}`
	failed := `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"denied"}]}}`
	s := &claudeStream{}
	s.line([]byte(call))
	s.line([]byte(failed))
	s.checkCollaboration()
	if s.result.ToolFailures != 1 || s.result.NativeError != ErrCollaborationUnavailable {
		t.Fatalf("outage not reported: %+v", s.result)
	}
}

func TestClaudeIncreasingInvocationCountersAndReplay(t *testing.T) {
	for _, raw := range []string{
		`{"type":"result","subtype":"success","session_id":"s","modelUsage":{"sonnet":{"inputTokens":28,"cacheReadInputTokens":900786,"cacheCreationInputTokens":43090,"outputTokens":9065}}}`,
		`{"type":"result","subtype":"success","session_id":"s","modelUsage":{"sonnet":{"inputTokens":30,"cacheReadInputTokens":950000,"cacheCreationInputTokens":52000,"outputTokens":10000}}}`,
	} {
		stream := &claudeStream{resumed: true}
		stream.line([]byte(raw))
		stream.line([]byte(raw))
		if stream.result.NativeError != "" || len(stream.result.Usage) != 1 || stream.result.Usage[0].SessionCumulative {
			t.Fatalf("invocation/replay: %+v", stream.result)
		}
	}
	interrupted := &claudeStream{}
	interrupted.line([]byte(`{"type":"assistant","message":{"usage":{"input_tokens":99}}}`))
	if len(interrupted.result.Usage) != 0 {
		t.Fatal("partial usage invented an invocation total")
	}
}

func TestClaudeNativeBudgetCapIsOptInAndRoundedUp(t *testing.T) {
	spec := claudeFixture()
	args, err := ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(args, " "), "--max-budget-usd") {
		t.Fatal("no cap may be passed unless the runtime asked for one")
	}
	spec.MaxBudgetUSD = 0.0312
	args, err = ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	for i, arg := range args {
		if arg == "--max-budget-usd" {
			if args[i+1] != "0.04" {
				t.Fatalf("cap = %s, want 0.04", args[i+1])
			}
			return
		}
	}
	t.Fatal("cap was not passed")
}

func TestClaudeLeanProfilePreservesNativeCapabilities(t *testing.T) {
	spec := claudeFixture()
	args, err := ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--strict-mcp-config", "--disable-slash-commands"} {
		if strings.Contains(strings.Join(args, " "), flag) {
			t.Fatalf("the default profile must leave the harness unchanged, found %s", flag)
		}
	}
	spec.Launch = LaunchConfig{Kind: Claude, Profile: LaunchLean}
	args, err = ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, flag := range []string{"--mcp-config", "--allowedTools"} {
		if !strings.Contains(joined, flag) {
			t.Errorf("lean profile is missing %s: %s", flag, joined)
		}
	}
	for _, dangerous := range []string{"--dangerously-skip-permissions", "--tools", "--setting-sources", "--bare", "--strict-mcp-config", "--disable-slash-commands"} {
		if strings.Contains(joined, dangerous) {
			t.Errorf("lean profile must not weaken or hide anything else: %s", dangerous)
		}
	}
}

// The result Claude Code sent when it reached the cap the runtime gave it
// (Benchmark V1 gate, finding F2, #190): no result text, only a subtype and a
// list of errors.
const budgetResult = `{"type":"result","subtype":"error_max_budget_usd","is_error":true,"terminal_reason":"budget_exhausted","errors":["Reached maximum budget ($0.01)"],"session_id":"s1","total_cost_usd":0.0213,"usage":{"input_tokens":4,"cache_creation_input_tokens":900,"cache_read_input_tokens":1000,"output_tokens":12},"modelUsage":{"claude-sonnet-5-5":{"inputTokens":4,"cacheCreationInputTokens":900,"cacheReadInputTokens":1000,"outputTokens":12,"costUSD":0.0213}}}`

func TestClaudeBudgetStopIsNamedAndKeepsItsUsage(t *testing.T) {
	s := streamed([]string{`{"type":"system","subtype":"init","session_id":"s1"}`, budgetResult})
	if s.result.NativeError != ErrBudgetReached || !RuntimeVerdict(s.result.NativeError) {
		t.Fatalf("error = %q", s.result.NativeError)
	}
	if len(s.result.Usage) != 1 || *s.result.Usage[0].Output != 12 || *s.result.Usage[0].CostUSDEstimate != 0.0213 {
		t.Fatalf("usage = %+v", s.result.Usage)
	}
	// Any other failure keeps its provider text out of the runtime's verdicts.
	other := streamed([]string{`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"provider text"}`})
	if RuntimeVerdict(other.result.NativeError) || other.result.NativeError == ErrBudgetReached {
		t.Fatalf("error = %q", other.result.NativeError)
	}
}

// continuation is the recorded turn of Benchmark V1 run T03-C1 (Claude Code
// 2.1.332, #185), reduced to message ids and counters. The agent left a test
// run in the background, so the harness woke the session twice after its first
// result: one process, three successful results, exit code 0.
func continuation(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile("testdata/bench-t03-claude-continuation.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func isResult(line string) bool { return strings.HasPrefix(line, `{"type":"result"`) }

// streamed replays lines as one per-turn process.
func streamed(lines []string) *claudeStream {
	s := &claudeStream{fresh: true}
	for _, line := range lines {
		s.line([]byte(line))
	}
	return s
}

// assertContinuationUsage checks the harness's own account of the whole turn:
// 3,621,517 processed tokens and $0.8573.
func assertContinuationUsage(t *testing.T, usage []Usage) {
	t.Helper()
	if len(usage) != 1 {
		t.Fatalf("one model ran: %+v", usage)
	}
	u := usage[0]
	if *u.UncachedInput != 106 || *u.CacheRead != 3_520_773 || *u.CacheWrite != 83_562 || *u.Output != 17_076 ||
		*u.CostUSDEstimate != 0.8572973 || u.Partial {
		t.Fatalf("usage = %d/%d/%d/%d $%v partial=%t", *u.UncachedInput, *u.CacheRead, *u.CacheWrite, *u.Output, *u.CostUSDEstimate, u.Partial)
	}
}

func TestContinuedClaudeTurnSucceedsWithItsWholeUsage(t *testing.T) {
	s := streamed(continuation(t))
	if s.result.NativeError != "" || !s.completed {
		t.Fatalf("a successful continuation failed the turn: completed=%t error=%q", s.completed, s.result.NativeError)
	}
	if s.result.FinalText != "result 2" {
		t.Fatalf("final text = %q, want the last result's", s.result.FinalText)
	}
	assertContinuationUsage(t, s.result.Usage)
}

// A replayed event is not more work, wherever in the turn it arrives.
func TestContinuedClaudeTurnIgnoresReplay(t *testing.T) {
	recorded := continuation(t)
	var twice []string
	for _, line := range recorded {
		twice = append(twice, line, line)
	}
	earlier := slices.Clone(recorded)
	for _, line := range recorded {
		if isResult(line) {
			earlier = append(earlier, line) // every result again, after the last one
		}
	}
	for name, lines := range map[string][]string{
		"each event twice": twice, "earlier results after the last": earlier, "the whole stream twice": append(slices.Clone(recorded), recorded...),
	} {
		t.Run(name, func(t *testing.T) {
			s := streamed(lines)
			if s.result.NativeError != "" || !s.completed {
				t.Fatalf("completed=%t error=%q", s.completed, s.result.NativeError)
			}
			assertContinuationUsage(t, s.result.Usage)
		})
	}
}

// A second, different result with no work before it is not a continuation.
func TestClaudeResultWithoutWorkIsStillADuplicate(t *testing.T) {
	recorded := continuation(t)
	first := slices.IndexFunc(recorded, isResult)
	s := streamed(append(slices.Clone(recorded[:first+1]), strings.Replace(recorded[first], "result 0", "another answer", 1)))
	if s.result.NativeError != errDuplicateResult {
		t.Fatalf("error = %q", s.result.NativeError)
	}
}

// The continuation's own failure fails the turn, and the failure of an earlier
// result is not hidden by a later success. Both keep what the turn used.
func TestContinuedClaudeTurnKeepsAFailure(t *testing.T) {
	failed := func(line string) string {
		return strings.Replace(strings.Replace(line, `"subtype":"success"`, `"subtype":"error_during_execution"`, 1), `"is_error":false`, `"is_error":true`, 1)
	}
	for _, which := range []int{0, 2} {
		lines := continuation(t)
		n := 0
		for i, line := range lines {
			if isResult(line) {
				if n == which {
					lines[i] = failed(line)
				}
				n++
			}
		}
		s := streamed(lines)
		if !strings.HasPrefix(s.result.NativeError, "Claude turn failed") {
			t.Fatalf("result %d failed but the turn reports %q", which, s.result.NativeError)
		}
		assertContinuationUsage(t, s.result.Usage)
	}
}

// A turn cut off inside a continuation (Stop, a crash) did not complete. Its
// usage is every request the stream showed, never less than the results before
// the cut reported, and marked partial.
func TestClaudeTurnCutOffInAContinuation(t *testing.T) {
	recorded := continuation(t)
	last := len(recorded) - 1 // the final result
	s := streamed(recorded[:last])
	if s.completed {
		t.Fatal("a continuation without a result counts as completed")
	}
	s.keepObservedRequests()
	if len(s.result.Usage) != 1 {
		t.Fatalf("usage = %+v", s.result.Usage)
	}
	u := s.result.Usage[0]
	if !u.Partial || u.SessionCumulative || *u.UncachedInput != 106 || *u.CacheRead != 3_520_773 || *u.CacheWrite != 83_562 {
		t.Fatalf("input is not the sum of the turn's requests: %+v", u)
	}
	// Output and cost are known up to the second result.
	if u.Output == nil || *u.Output != 16_900 || u.CostUSDEstimate == nil || *u.CostUSDEstimate != 0.8255764000000001 {
		t.Fatalf("output or cost of the completed part is lost: %+v", u)
	}
	s.keepObservedRequests()
	if len(s.result.Usage) != 1 || *s.result.Usage[0].CacheRead != 3_520_773 {
		t.Fatal("keeping the observed requests twice changed the usage")
	}
}

// A harness version that reports modelUsage per result, not per process, is
// recognised by the turn's own requests and added up.
func TestContinuedClaudeTurnAddsUpIncrementalReports(t *testing.T) {
	const (
		first   = `{"type":"assistant","session_id":"s","parent_tool_use_id":null,"message":{"id":"m1","model":"m","usage":{"input_tokens":1,"cache_read_input_tokens":10,"cache_creation_input_tokens":5}}}`
		second  = `{"type":"assistant","session_id":"s","parent_tool_use_id":null,"message":{"id":"m2","model":"m","usage":{"input_tokens":2,"cache_read_input_tokens":20,"cache_creation_input_tokens":6}}}`
		result1 = `{"type":"result","subtype":"success","session_id":"s","usage":{"input_tokens":1,"cache_read_input_tokens":10,"cache_creation_input_tokens":5,"output_tokens":7},"modelUsage":{"m":{"inputTokens":1,"cacheReadInputTokens":10,"cacheCreationInputTokens":5,"outputTokens":7,"costUSD":0.25}}}`
		result2 = `{"type":"result","subtype":"success","session_id":"s","usage":{"input_tokens":2,"cache_read_input_tokens":20,"cache_creation_input_tokens":6,"output_tokens":8},"modelUsage":{"m":{"inputTokens":2,"cacheReadInputTokens":20,"cacheCreationInputTokens":6,"outputTokens":8,"costUSD":0.5}}}`
	)
	s := streamed([]string{first, result1, second, result2})
	if s.result.NativeError != "" || len(s.result.Usage) != 1 {
		t.Fatalf("result = %+v", s.result)
	}
	u := s.result.Usage[0]
	if *u.UncachedInput != 3 || *u.CacheRead != 30 || *u.CacheWrite != 11 || *u.Output != 15 || *u.CostUSDEstimate != 0.75 {
		t.Fatalf("usage = %+v", u)
	}
}

// A resumed session's totals still include earlier turns after a continuation:
// the turn's proven tokens stay beside them.
func TestContinuedClaudeTurnOfAResumedSession(t *testing.T) {
	var lines []string
	for _, line := range continuation(t) {
		if isResult(line) {
			// Each modelUsage also totals an earlier turn of 1,000,000 cache reads.
			for _, total := range []struct{ own, session string }{{"2899999", "3899999"}, {"3337404", "4337404"}, {"3520773", "4520773"}} {
				line = strings.Replace(line, `"cacheReadInputTokens":`+total.own, `"cacheReadInputTokens":`+total.session, 1)
			}
		}
		lines = append(lines, line)
	}
	s := &claudeStream{resumed: true, fresh: true}
	for _, line := range lines {
		s.line([]byte(line))
	}
	want := TurnTokens{UncachedInput: 106, CacheRead: 3_520_773, CacheWrite: 83_562, Output: 17_076}
	if s.result.NativeError != "" || len(s.result.Usage) != 1 || !s.result.Usage[0].SessionCumulative ||
		s.result.Usage[0].Turn == nil || *s.result.Usage[0].Turn != want || *s.result.Usage[0].CacheRead != 4_520_773 {
		t.Fatalf("usage = %+v error=%q", s.result.Usage, s.result.NativeError)
	}
}

// The same turn through the adapter and a real process, for every way it can
// end. Its evidence holds each event once, in order.
func TestContinuedClaudeProcess(t *testing.T) {
	recording, err := filepath.Abs("testdata/bench-t03-claude-continuation.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	whole := len(continuation(t))
	for _, test := range []struct {
		ending   string
		events   int
		exitCode int
		partial  bool
		stopped  bool
	}{
		{ending: "complete", events: whole},
		{ending: "fail", events: whole, exitCode: 3},
		{ending: "crash", events: whole - 1, exitCode: 3, partial: true},
		{ending: "hang", events: whole - 1, partial: true, stopped: true},
	} {
		t.Run(test.ending, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			h := newFakeClaude(t)
			var seen []int
			result, err := ClaudeAdapter{}.Run(ctx, h.spec("CONTINUED "+recording+" "+test.ending), func(e Event) {
				seen = append(seen, e.Seq)
				if test.stopped && e.Seq == whole-1 {
					cancel() // the Director's Stop
				}
			})
			if err != nil || result.NativeError != "" || result.Interrupted != test.stopped {
				t.Fatalf("result = %+v, %v", result, err)
			}
			if !test.stopped && result.ExitCode != test.exitCode {
				t.Fatalf("exit code = %d", result.ExitCode)
			}
			if len(seen) != test.events || !slices.IsSorted(seen) {
				t.Fatalf("%d events: %v", len(seen), seen)
			}
			if !test.partial {
				assertContinuationUsage(t, result.Usage)
				return
			}
			if len(result.Usage) != 1 || !result.Usage[0].Partial || *result.Usage[0].CacheRead != 3_520_773 {
				t.Fatalf("usage = %+v", result.Usage)
			}
		})
	}
}

// TestFakeClaudeProcess is the stand-in harness the per-turn Claude tests
// launch: the test binary re-executed with AE_FAKE_CLAUDE set. It answers the
// prompt it reads from standard input and exits. It exercises the adapter; it
// says nothing about the real CLI.
func TestFakeClaudeProcess(t *testing.T) {
	if os.Getenv("AE_FAKE_CLAUDE") != "1" {
		t.Skip("stand-in harness, started by the tests below")
	}
	args := strings.Join(os.Args, " ")
	out := func(v map[string]any) {
		data, _ := json.Marshal(v)
		fmt.Println(string(data))
	}
	crashWithUsage := func() {
		for _, request := range []struct {
			id, model          string
			input, read, write int
		}{
			{"crash-1", "claude-sonnet-4-6", 2, 100, 10},
			{"crash-1", "claude-sonnet-4-6", 2, 100, 10}, // duplicate stream event
			{"crash-2", "claude-sonnet-4-6", 3, 200, 20},
		} {
			out(map[string]any{"type": "assistant", "session_id": "native-1", "message": map[string]any{
				"id": request.id, "model": request.model, "content": []any{}, "usage": map[string]any{
					"input_tokens": request.input, "cache_read_input_tokens": request.read,
					"cache_creation_input_tokens": request.write, "output_tokens": 7,
				},
			}})
		}
		os.Exit(3)
	}
	reply := func(turn int, prompt string) {
		text := fmt.Sprintf("turn=%d pid=%d budget=%v resume=%v append=%v token=%s",
			turn, os.Getpid(), strings.Contains(args, "--max-budget-usd"),
			strings.Contains(args, "--resume"), strings.Count(args, "--append-system-prompt"), os.Getenv("AE_TOKEN"))
		// SCOPED reports this turn's own requests; CUMULATIVE reports a total
		// over every turn of the process, as a process-scoped harness would.
		request := map[string]any{"input_tokens": 2, "cache_read_input_tokens": 100, "cache_creation_input_tokens": 10, "output_tokens": 1}
		result := map[string]any{"input_tokens": 3, "output_tokens": 4}
		var models map[string]any
		if strings.HasPrefix(prompt, "INVOCATION") {
			// A Claude Code 2.1.59 process: modelUsage totals every turn the
			// process ran, including work the stream does not show (one
			// uncached and 500 cache-write tokens a turn) and an auxiliary model.
			out(map[string]any{"type": "system", "subtype": "init", "session_id": "native-1", "claude_code_version": "2.1.59"})
			result = map[string]any{"input_tokens": 4, "cache_read_input_tokens": 200, "cache_creation_input_tokens": 20, "output_tokens": 9}
			models = map[string]any{
				"claude-sonnet-4-6": map[string]any{"inputTokens": 5 * turn, "outputTokens": 12 * turn,
					"cacheReadInputTokens": 200 * turn, "cacheCreationInputTokens": 520 * turn, "costUSD": 0.02 * float64(turn)},
				"claude-haiku-4-5": map[string]any{"inputTokens": 50 * turn, "outputTokens": 5 * turn,
					"cacheReadInputTokens": 0, "cacheCreationInputTokens": 0, "costUSD": 0.001 * float64(turn)},
			}
			for _, id := range []string{"m1", "m1", "m2"} {
				out(map[string]any{"type": "assistant", "session_id": "native-1", "parent_tool_use_id": nil,
					"message": map[string]any{"id": fmt.Sprintf("%s-%d", id, turn), "content": []any{}, "usage": request}})
			}
		} else if scale := map[bool]int{true: turn, false: 1}[strings.HasPrefix(prompt, "CUMULATIVE")]; strings.HasPrefix(prompt, "SCOPED") || strings.HasPrefix(prompt, "CUMULATIVE") {
			result = map[string]any{"input_tokens": 4 * scale, "cache_read_input_tokens": 200 * scale, "cache_creation_input_tokens": 20 * scale, "output_tokens": 9}
			models = map[string]any{"claude-sonnet-4-6": map[string]any{"inputTokens": 4 * scale, "outputTokens": 9,
				"cacheReadInputTokens": 200 * scale, "cacheCreationInputTokens": 20 * scale, "costUSD": 0.01}}
			for _, id := range []string{"m1", "m1", "m2"} { // one message streams as several events
				out(map[string]any{"type": "assistant", "session_id": "native-1", "parent_tool_use_id": nil,
					"message": map[string]any{"id": fmt.Sprintf("%s-%d", id, turn), "content": []any{}, "usage": request}})
			}
		} else {
			out(map[string]any{"type": "assistant", "session_id": "native-1", "message": map[string]any{"id": "m", "content": []any{}}})
		}
		event := map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": text, "session_id": "native-1",
			"usage": result, "total_cost_usd": 0.01}
		if models != nil {
			event["modelUsage"] = models
		}
		out(event)
	}
	prompt, _ := bufio.NewReader(os.Stdin).ReadString(0)
	if strings.HasPrefix(prompt, "CRASH_WITH_USAGE") {
		crashWithUsage()
	}
	if file, ending, ok := strings.Cut(strings.TrimPrefix(prompt, "CONTINUED "), " "); ok && strings.HasPrefix(prompt, "CONTINUED ") {
		continuedTurn(file, ending)
	}
	reply(1, prompt)
	os.Exit(0)
}

// continuedTurn plays a recorded turn that reports several results. "complete"
// plays all of it, "fail" exits with an error after it, and "crash" and "hang"
// stop before the last result.
func continuedTurn(file, ending string) {
	data, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(9)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if ending == "crash" || ending == "hang" {
		lines = lines[:len(lines)-1]
	}
	fmt.Println(strings.Join(lines, "\n"))
	switch ending {
	case "complete":
		os.Exit(0)
	case "hang":
		time.Sleep(time.Minute)
	}
	os.Exit(3)
}

// fakeClaude launches the stand-in harness as a per-turn Claude binary.
type fakeClaude struct {
	binary  string
	workdir string
}

func newFakeClaude(t *testing.T) *fakeClaude {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "claude")
	body := fmt.Sprintf("#!/bin/sh\nexec env AE_FAKE_CLAUDE=1 '%s' -test.run='^TestFakeClaudeProcess$' -- \"$@\"\n", exe)
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return &fakeClaude{binary: script, workdir: t.TempDir()}
}

func (h *fakeClaude) spec(prompt string) TurnSpec {
	return TurnSpec{
		Binary:       Binary{Kind: Claude, Path: h.binary, Version: "fake"},
		Workdir:      h.workdir,
		SessionID:    "ses_1",
		Prompt:       prompt,
		NewSessionID: "00000000-0000-4000-8000-000000000001",
		MCPURL:       "http://127.0.0.1:41001/mcp",
		Token:        "aet_perturn",
		MaxBudgetUSD: 1,
	}
}

func assertInvocationUsage(t *testing.T, result TurnResult) {
	t.Helper()
	if len(result.Usage) != 2 {
		t.Fatalf("the invocation's report is the turn's: %+v", result)
	}
	for _, c := range []struct {
		model                      string
		input, read, write, output int64
		cost                       float64
	}{
		{"claude-haiku-4-5", 50, 0, 0, 5, 0.001},
		{"claude-sonnet-4-6", 5, 200, 520, 12, 0.02},
	} {
		u := usageOf(t, result, c.model)
		if u.Partial || u.SessionCumulative || u.Turn != nil || *u.UncachedInput != c.input || *u.CacheRead != c.read ||
			*u.CacheWrite != c.write || *u.Output != c.output || u.CostUSDEstimate == nil || *u.CostUSDEstimate != c.cost {
			t.Fatalf("%s must carry the invocation's counters and cost: %+v", c.model, u)
		}
	}
}

func assertCrashUsage(t *testing.T, result TurnResult) {
	t.Helper()
	if result.Interrupted || len(result.Usage) != 1 {
		t.Fatalf("observed crash usage must be retained as one partial row: %+v", result)
	}
	u := result.Usage[0]
	if u.Model != "claude-sonnet-4-6" || !u.Partial || u.SessionCumulative || u.Turn != nil ||
		u.UncachedInput == nil || *u.UncachedInput != 5 || u.CacheRead == nil || *u.CacheRead != 300 ||
		u.CacheWrite == nil || *u.CacheWrite != 30 || u.Output != nil || u.CostUSDEstimate != nil {
		t.Fatalf("crash usage must be a deduplicated input lower bound with unknown output and cost: %+v", u)
	}
}

func usageOf(t *testing.T, r TurnResult, model string) Usage {
	t.Helper()
	for _, u := range r.Usage {
		if u.Model == model {
			return u
		}
	}
	t.Fatalf("no usage for %s in %+v", model, r.Usage)
	return Usage{}
}
