package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The NATIVE launch is the measured baseline: its arguments and MCP
// configuration must stay byte-identical to 99d74b0 (M1.1 audit, acceptance
// criterion 1). These golden values were taken from that revision.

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
		"mcp__agentic_engineering__claim_task", "mcp__agentic_engineering__update_task", "mcp__agentic_engineering__submit_review",
		"--settings", `{"sandbox":{"enabled":true,"autoAllowBashIfSandboxed":true,"allowUnsandboxedCommands":false,"filesystem":{"allowWrite":["/tmp/ae-native-cache/ses_1"]}}}`,
		"--permission-mode", "acceptEdits", "--add-dir", "/work/other", "--model", "sonnet", "--effort", "high",
		"--max-budget-usd", "1.24", "--session-id", "11111111-2222-3333-4444-555555555555", "--append-system-prompt", "bootstrap"}
	if !slices.Equal(args, want) {
		t.Fatalf("NATIVE Claude arguments changed:\n got %q\nwant %q", args, want)
	}

	review := goldenSpec(Claude)
	review.Access, review.CacheDirectory, review.MaxBudgetUSD = AccessReview, "", 0
	review.NewSessionID, review.NativeSessionID, review.SessionInstructions = "", "11111111-2222-3333-4444-555555555555", "stored"
	args, err = claudeArgs(review, "/tmp/mcp.json", true)
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"-p", "--output-format", "stream-json", "--input-format", "stream-json", "--verbose", "--mcp-config", "/tmp/mcp.json", "--allowedTools",
		"mcp__agentic_engineering__send_message", "mcp__agentic_engineering__read_messages", "mcp__agentic_engineering__get_objective",
		"mcp__agentic_engineering__claim_task", "mcp__agentic_engineering__update_task", "mcp__agentic_engineering__submit_review",
		"--settings", `{"sandbox":{"enabled":true,"autoAllowBashIfSandboxed":true,"allowUnsandboxedCommands":false}}`,
		"--add-dir", "/work/other", "--model", "sonnet", "--effort", "high",
		"--resume", "11111111-2222-3333-4444-555555555555", "--append-system-prompt", "stored"}
	if !slices.Equal(args, want) {
		t.Fatalf("NATIVE persistent Claude arguments changed:\n got %q\nwant %q", args, want)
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
	if got := strings.Join(codexServerArgs(spec), " "); got != `app-server --listen stdio:// -c mcp_servers.agentic_engineering.url="http://127.0.0.1:4100/mcp" -c mcp_servers.agentic_engineering.bearer_token_env_var="AE_TOKEN" -c mcp_servers.agentic_engineering.default_tools_approval_mode="approve"` {
		t.Fatalf("NATIVE Codex app-server arguments changed: %s", got)
	}
}
