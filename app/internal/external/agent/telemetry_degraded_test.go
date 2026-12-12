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
