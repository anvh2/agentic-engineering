package acpclient

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

func TestClaudeProcessEnvironment(t *testing.T) {
	cfg := &agent.ClaudeTelemetry{
		Endpoint: "http://127.0.0.1:4318",
		Token:    strings.Repeat("ab", 32),
	}
	env, err := claudeProcessEnvironment("Claude", "/usr/bin", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if env["CLAUDE_CODE_ENABLE_TELEMETRY"] != "1" || env["PATH"] != "/usr/bin" ||
		env["INITIAL_AGENT_MODE"] != "read-only" {
		t.Fatal("unexpected Claude environment")
	}
	if _, err := claudeProcessEnvironment("Codex", "/usr/bin", cfg); err == nil {
		t.Fatal("Claude configuration accepted for Codex")
	}
	env, err = claudeProcessEnvironment("Claude", "/usr/bin")
	if err != nil || env["CLAUDE_CODE_ENABLE_TELEMETRY"] != "" {
		t.Fatal("telemetry enabled without explicit configuration")
	}
}
