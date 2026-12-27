package agent

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestModelRejected(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{text: `Codex turn failed: {"code":"model_not_in_accessible_catalog"}`, want: true},
		{
			text: "Claude turn failed: There's an issue with the selected model (x). It may not exist.",
			want: true,
		},
		{text: "Codex turn failed: stream disconnected"},
		{text: "Claude turn failed: the model produced no output"},
		{text: ""},
	}
	for _, tc := range cases {
		if got := ModelRejected(tc.text); got != tc.want {
			t.Errorf("ModelRejected(%q) = %t, want %t", tc.text, got, tc.want)
		}
	}
}

func TestProviderLimited(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{text: "Codex turn failed: You’ve hit your usage limit. Upgrade to Pro or try again at 1:08 AM.", want: true},
		{text: "Claude turn failed: 5-hour limit reached ∙ resets 3am", want: true},
		{text: "Claude reported an error (code -32603): Internal error: You've hit your 5-hour limit · resets 4:50am (Asia/Saigon)", want: true},
		{text: "Claude turn failed: You've hit your weekly limit · resets Mon 9am", want: true},
		{text: `Claude turn failed: {"type":"rate_limit_error"}`, want: true},
		{text: "Codex turn failed: 429 Too Many Requests", want: true},
		{text: "Codex turn failed: insufficient_quota", want: true},
		{text: "Claude turn failed: Weekly limit reached", want: true},
		{text: "Claude turn failed: limit reached, resets at 9pm", want: true},
		{text: "Claude turn failed: Context limit reached"},
		{text: "Codex turn failed: max turns limit reached"},
		{text: "Codex turn failed: stream disconnected"},
		{text: "Codex turn failed: model_not_found"},
		{text: "Claude turn failed: Weekly limit reached ∙ resets Mon 9am", want: true},
		{text: "Claude turn failed: context window limit reached, conversation too long"},
		{text: "Codex turn failed: tool output limit reached"},
		{text: ""},
	}
	for _, tc := range cases {
		if got := ProviderLimited(tc.text); got != tc.want {
			t.Errorf("ProviderLimited(%q) = %t, want %t", tc.text, got, tc.want)
		}
	}
}

func TestTurnEnvExportsOnlyWellFormedTraceContext(t *testing.T) {
	trace := "0123456789abcdef0123456789abcdef"
	valid := "00-" + trace + "-0123456789abcdef-01"
	env := func(spec TurnSpec) map[string]string {
		out := map[string]string{}
		for _, kv := range TurnEnv(spec, nil) {
			if k, v, ok := strings.Cut(kv, "="); ok {
				out[k] = v
			}
		}
		return out
	}
	got := env(TurnSpec{Traceparent: valid})
	if got["TRACEPARENT"] != valid || got["AE_TRACE_ID"] != trace {
		t.Fatalf("trace context not exported: %q %q", got["TRACEPARENT"], got["AE_TRACE_ID"])
	}
	for _, bad := range []string{"", "garbage", "00-short-0123456789abcdef-01", "00-" + trace + "-short-01"} {
		got := env(TurnSpec{Traceparent: bad})
		if _, ok := got["TRACEPARENT"]; ok {
			t.Errorf("malformed %q must not be exported", bad)
		}
		if _, ok := got["AE_TRACE_ID"]; ok {
			t.Errorf("malformed %q must not export a trace id", bad)
		}
	}
}

func goldenSpec(kind Kind) TurnSpec {
	return TurnSpec{
		Binary:         Binary{Kind: kind, Path: "/bin/native", Version: "1"},
		Workdir:        "/work/repo",
		NewSessionID:   "11111111-2222-3333-4444-555555555555",
		Prompt:         "task",
		Instructions:   "bootstrap",
		MCPURL:         "http://127.0.0.1:4100/mcp",
		Token:          "secret",
		Model:          "sonnet",
		Effort:         "high",
		AddDirs:        []string{"/work/other"},
		Access:         AccessImplement,
		CacheDirectory: "/tmp/ae-native-cache/ses_1",
		MaxBudgetUSD:   1.234,
	}
}

func TestNativeClaudeArgsGolden(t *testing.T) {
	args, err := ClaudeArgs(goldenSpec(Claude), "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-p", "--output-format", "stream-json", "--verbose", "--mcp-config", "/tmp/mcp.json", "--allowedTools",
		"mcp__agentic_engineering__send_message", "mcp__agentic_engineering__read_messages", "mcp__agentic_engineering__get_objective",
		"mcp__agentic_engineering__submit_review", "mcp__agentic_engineering__search_context", "mcp__agentic_engineering__read_context",
		"--settings", `{"sandbox":{"enabled":true,"autoAllowBashIfSandboxed":true,"allowUnsandboxedCommands":false,"filesystem":{"allowWrite":["/tmp/ae-native-cache/ses_1"]}}}`,
		"--permission-mode", "acceptEdits", "--add-dir", "/work/other", "--model", "sonnet", "--effort", "high",
		"--max-budget-usd", "1.24", "--session-id", "11111111-2222-3333-4444-555555555555", "--append-system-prompt", "bootstrap"}
	if !slices.Equal(args, want) {
		t.Fatalf("NATIVE Claude arguments changed:\n got %q\nwant %q", args, want)
	}

	native := goldenSpec(Claude)
	native.Access = AccessNative
	args, err = ClaudeArgs(native, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(args, "--settings") || slices.Contains(args, "--permission-mode") {
		t.Fatalf("a native-access NATIVE turn must not carry settings: %q", args)
	}
}

func TestNativeClaudeMCPConfigGolden(t *testing.T) {
	dir := t.TempDir()
	path, err := writeClaudeMCPConfig(dir, "http://127.0.0.1:4100/mcp", false)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"mcpServers":{"agentic_engineering":{"headers":{"Authorization":"Bearer ${AE_TOKEN}"},"type":"http","url":"http://127.0.0.1:4100/mcp"}}}`
	if string(data) != want || filepath.Base(path) != "mcp.json" {
		t.Fatalf("NATIVE MCP configuration changed:\n got %s\nwant %s", data, want)
	}
}

func TestNativeCodexArgsGolden(t *testing.T) {
	spec := goldenSpec(Codex)
	spec.NewSessionID = ""
	args, err := CodexArgs(spec)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"exec", "--json", "--sandbox", "workspace-write", "--cd", "/work/repo",
		"-c", `mcp_servers.agentic_engineering.url="http://127.0.0.1:4100/mcp"`,
		"-c", `mcp_servers.agentic_engineering.bearer_token_env_var="AE_TOKEN"`,
		"-c", `mcp_servers.agentic_engineering.default_tools_approval_mode="approve"`,
		"--add-dir", "/work/other", "--model", "sonnet", "-c", `model_reasoning_effort="high"`,
		"-c", `developer_instructions="bootstrap"`, "-"}
	if !slices.Equal(args, want) {
		t.Fatalf("NATIVE Codex arguments changed:\n got %q\nwant %q", args, want)
	}
}

func mockNative(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mock-native")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func claudeSpec(t *testing.T, binary string) TurnSpec {
	t.Helper()
	return TurnSpec{
		Binary:       Binary{Kind: Claude, Path: binary},
		Workdir:      t.TempDir(),
		Prompt:       "Read your objective",
		MCPURL:       "http://127.0.0.1:42123/mcp",
		Token:        "turn-token",
		NewSessionID: "00000000-0000-4000-8000-000000000001",
	}
}

const claudeResult = `printf '%s\n' '{"type":"result","subtype":"success","session_id":"00000000-0000-4000-8000-000000000001","result":"ok"}'`

func TestInvalidClaudeTelemetryNeverFailsTheTurnAndNeverReachesTheChild(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "env")
	binary := mockNative(t, `env > "`+envFile+"\"\n"+claudeResult+"\n")
	spec := claudeSpec(t, binary)
	spec.Telemetry = &ClaudeTelemetry{Endpoint: "http://203.0.113.9:4318", Token: strings.Repeat("ab", 32)}
	result, err := ClaudeAdapter{}.Run(context.Background(), spec, func(Event) {})
	if err != nil || result.ExitCode != 0 || result.FinalText != "ok" {
		t.Fatalf("optional telemetry must not fail the turn: %v %+v", err, result)
	}
	if result.TelemetryDegraded != TelemetryInvalidConfiguration {
		t.Fatalf("the skipped telemetry must be reported: %q", result.TelemetryDegraded)
	}
	env, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"OTEL_EXPORTER_OTLP", "CLAUDE_CODE_ENABLE_TELEMETRY", strings.Repeat("ab", 32), "203.0.113.9"} {
		if strings.Contains(string(env), leaked) {
			t.Fatalf("a rejected configuration or its credential must not reach the child: %s", leaked)
		}
	}
}

func TestValidClaudeTelemetryIsPassedAndNotReportedDegraded(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "env")
	binary := mockNative(t, `env > "`+envFile+"\"\n"+claudeResult+"\n")
	spec := claudeSpec(t, binary)
	spec.Telemetry = &ClaudeTelemetry{Endpoint: "http://127.0.0.1:4318", Token: strings.Repeat("ab", 32)}
	result, err := ClaudeAdapter{}.Run(context.Background(), spec, func(Event) {})
	if err != nil || result.TelemetryDegraded != "" {
		t.Fatalf("%v %+v", err, result)
	}
	env, _ := os.ReadFile(envFile)
	if !strings.Contains(string(env), "OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318") ||
		!strings.Contains(string(env), "OTEL_LOG_USER_PROMPTS=0") {
		t.Fatalf("configured telemetry must reach the child with prompt logging off:\n%s", env)
	}
}

func TestTurnEnvPutsTheHarnessDirectoryFirst(t *testing.T) {
	spec := TurnSpec{Binary: Binary{Kind: Claude, Path: "/home/me/.nvm/versions/node/v22/bin/claude"}}
	path := ""
	for _, kv := range TurnEnv(spec, nil) {
		if value, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = value
		}
	}
	if !strings.HasPrefix(path, "/home/me/.nvm/versions/node/v22/bin"+string(os.PathListSeparator)) {
		t.Fatalf("PATH = %q; want the harness directory first", path)
	}
	for _, kv := range TurnEnv(TurnSpec{Binary: Binary{Path: "/mock/claude"}}, nil) {
		if strings.HasPrefix(kv, "PATH=/mock") {
			t.Fatalf("simulated binary leaked into PATH: %q", kv)
		}
	}
}

func TestTurnEnvAddsTheCLILastAndNamesTheWorktrees(t *testing.T) {
	values := func(spec TurnSpec) map[string]string {
		out := map[string]string{}
		for _, kv := range TurnEnv(spec, nil) {
			key, value, _ := strings.Cut(kv, "=")
			out[key] = value
		}
		return out
	}
	separator := string(os.PathListSeparator)
	got := values(TurnSpec{
		Binary:       Binary{Kind: Claude, Path: "/home/me/bin/claude"},
		CLIDirectory: "/data/bin",
		Worktrees:    []string{"/work/app", "/work/docs"},
	})
	if path := got["PATH"]; !strings.HasPrefix(path, "/home/me/bin"+separator) || !strings.HasSuffix(path, separator+"/data/bin") {
		t.Errorf("PATH = %q; want the harness first and the CLI last", path)
	}
	if got[models.WorktreesEnv] != "/work/app"+separator+"/work/docs" {
		t.Errorf("worktrees = %q", got[models.WorktreesEnv])
	}
	// The simulated harness has no directory of its own.
	if path := values(TurnSpec{CLIDirectory: "/data/bin"})["PATH"]; !strings.HasSuffix(path, separator+"/data/bin") {
		t.Errorf("PATH without a harness = %q", path)
	}
	bare := values(TurnSpec{})
	if _, set := bare[models.WorktreesEnv]; set || strings.HasSuffix(bare["PATH"], separator) {
		t.Errorf("an empty spec changed the environment: %v", bare)
	}
	// The turn holds no credential for the CLI.
	for key := range got {
		if strings.HasPrefix(key, "ANTRA_") && key != models.WorktreesEnv {
			t.Errorf("%s reached the turn", key)
		}
	}
}

func TestTurnEnvPointsGoAtTheIssueWorkspace(t *testing.T) {
	has := func(spec TurnSpec) string {
		for _, kv := range TurnEnv(spec, nil) {
			if value, ok := strings.CutPrefix(kv, "GOWORK="); ok {
				return value
			}
		}
		return ""
	}
	if got := has(TurnSpec{GoWork: "/tmp/ae-native-cache/7/go.work"}); got != "/tmp/ae-native-cache/7/go.work" {
		t.Fatalf("GOWORK = %q", got)
	}
	if got := has(TurnSpec{}); got != "" {
		t.Fatalf("GOWORK without a workspace = %q", got)
	}
}

func TestTurnEnvPointsGoAtTheSharedBuildCache(t *testing.T) {
	for _, kv := range TurnEnv(TurnSpec{CacheDirectory: "/tmp/ae-native-cache"}, nil) {
		if value, ok := strings.CutPrefix(kv, "GOCACHE="); ok {
			if value != "/tmp/ae-native-cache/go-build" {
				t.Fatalf("GOCACHE = %q", value)
			}
			return
		}
	}
	t.Fatal("GOCACHE is not set")
}

func TestProviderUnavailable(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{text: `Claude turn failed: API Error: 529 {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`, want: true},
		{text: "Claude turn failed: API Error: 500 Internal server error", want: true},
		{text: "Claude turn failed: API Error: Connection error.", want: true},
		{text: "Codex turn failed: stream disconnected before completion: error sending request", want: true},
		{text: "Codex turn failed: unexpected status 503 Service Unavailable", want: true},
		{text: "Codex turn failed: 429 Too Many Requests"},
		{text: "Claude turn failed: 5-hour limit reached ∙ resets 3am"},
		{text: "Claude turn failed: API Error: 400 invalid request"},
		{text: "Codex turn failed: model_not_found"},
		{text: "provider unavailable"},
		{text: ""},
	}
	for _, tc := range cases {
		if got := ProviderUnavailable(tc.text); got != tc.want {
			t.Errorf("ProviderUnavailable(%q) = %t, want %t", tc.text, got, tc.want)
		}
	}
}
