package discovery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestUnsupportedAgent(t *testing.T) {
	if s := Scan(context.Background(), "unknown", ""); s.State != "Error" {
		t.Fatalf("unexpected status: %+v", s)
	}
}
func TestRelativeOverride(t *testing.T) {
	if s := Scan(context.Background(), "CLAUDE", "relative/claude"); s.State != "Error" {
		t.Fatalf("unexpected status: %+v", s)
	}
}
func TestMissingOverride(t *testing.T) {
	if s := Scan(context.Background(), "CODEX", "/nonexistent/agentic-engineering-test/codex"); s.State != "NOT_INSTALLED" {
		t.Fatalf("unexpected status: %+v", s)
	}
}

func TestScanCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if status := Scan(ctx, "CODEX", ""); status.State != "Error" || status.Diagnostic != "Native CLI scan cancelled" {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestCodexAuthentication(t *testing.T) {
	for _, tc := range []struct {
		name, stdout, stderr, want string
		err                        error
	}{
		{
			"stdout",
			"Logged in using ChatGPT",
			"",
			"CONNECTED",
			nil,
		},
		{
			"stderr",
			"",
			"Logged in using ChatGPT",
			"CONNECTED",
			nil,
		},
		{
			"warning",
			"warning",
			"Logged in using ChatGPT",
			"CONNECTED",
			nil,
		},
		{
			"failed",
			"",
			"Logged in using ChatGPT",
			"DETECTED",
			errors.New("failed"),
		},
		{
			"logged out",
			"",
			"Not logged in",
			"LOGIN_REQUIRED",
			errors.New("exit 1"),
		},
		{
			"unknown",
			"",
			"unexpected",
			"DETECTED",
			nil,
		},
		{
			"conflict",
			"Not logged in",
			"Logged in using ChatGPT",
			"DETECTED",
			nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, got := codexAuthentication(tc.stdout, tc.stderr, tc.err)
			if got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
}
func TestScanCodexStderr(t *testing.T) {
	path := filepath.Join(t.TempDir(), "codex")
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'codex-cli 0.161.0'; else echo 'Logged in using ChatGPT' >&2; fi\n"
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if s := Scan(context.Background(), "CODEX", path); s.State != "CONNECTED" || s.Version != "codex-cli 0.161.0" {
		t.Fatalf("unexpected status: %+v", s)
	}
}
