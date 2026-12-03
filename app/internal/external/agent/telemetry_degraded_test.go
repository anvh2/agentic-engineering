package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mockNative writes a shell script standing in for a native CLI. It is a mock
// subprocess: no Claude or Codex binary and no model is ever started.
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
		Binary: Binary{Kind: Claude, Path: binary}, Workdir: t.TempDir(), Prompt: "Read your objective",
		MCPURL: "http://127.0.0.1:42123/mcp", Token: "turn-token", NewSessionID: "00000000-0000-4000-8000-000000000001",
	}
}

const claudeResult = `printf '%s\n' '{"type":"result","subtype":"success","session_id":"00000000-0000-4000-8000-000000000001","result":"ok"}'`

func TestInvalidClaudeTelemetryNeverFailsTheTurnAndNeverReachesTheChild(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "env")
	binary := mockNative(t, `env > "`+envFile+"\"\n"+claudeResult+"\n")
	spec := claudeSpec(t, binary)
	// A non-loopback endpoint is an unsafe destination for the receiver credential.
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

const codexDone = `printf '%s\n' '{"type":"thread.started","thread_id":"native"}' '{"type":"turn.completed"}'`

func codexSpec(t *testing.T, binary string) TurnSpec {
	t.Helper()
	return TurnSpec{Binary: Binary{Kind: Codex, Path: binary}, Workdir: t.TempDir(), Prompt: "Read your objective",
		MCPURL: "http://127.0.0.1:42123/mcp", Token: "turn-token"}
}

func TestUnstageableCodexProfileRunsWithoutTelemetryAndReportsIt(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	binary := mockNative(t, `printf '%s\n' "$@" > "`+argsFile+"\"\n"+codexDone+"\n")
	spec := codexSpec(t, binary)
	spec.CodexTelemetry = &CodexTelemetryTarget{Home: "relative/home", Config: CodexTelemetry{Endpoint: "http://127.0.0.1:4318"}, Token: strings.Repeat("cd", 32)}
	result, err := CodexAdapter{}.Run(context.Background(), spec, func(Event) {})
	if err != nil || result.TelemetryDegraded != TelemetryProfileUnavailable {
		t.Fatalf("a profile that cannot be staged must degrade, not fail: %v %+v", err, result)
	}
	args, _ := os.ReadFile(argsFile)
	if strings.Contains(string(args), "--profile") || strings.Contains(string(args), strings.Repeat("cd", 32)) {
		t.Fatalf("no profile or credential may be passed: %s", args)
	}
}

func TestCodexProfileCleanupFailureDegradesInsteadOfFailingACompletedTurn(t *testing.T) {
	home := t.TempDir()
	// The mock child locks the profile directory so removal fails afterwards.
	binary := mockNative(t, `chmod 500 "$CODEX_HOME"`+"\n"+codexDone+"\n")
	spec := codexSpec(t, binary)
	spec.CodexTelemetry = &CodexTelemetryTarget{Home: home, Config: CodexTelemetry{Endpoint: "http://127.0.0.1:4318"}, Token: strings.Repeat("cd", 32)}
	t.Cleanup(func() { _ = os.Chmod(home, 0o700) })
	result, err := CodexAdapter{}.Run(context.Background(), spec, func(Event) {})
	if err != nil {
		t.Fatalf("a completed turn must survive a cleanup failure: %v", err)
	}
	if result.TelemetryDegraded != TelemetryCleanupFailed {
		t.Fatalf("the leftover profile must be reported: %q", result.TelemetryDegraded)
	}
	if result.ExitCode != 0 || result.NativeError != "" {
		t.Fatalf("the business outcome must be untouched: %+v", result)
	}
}
