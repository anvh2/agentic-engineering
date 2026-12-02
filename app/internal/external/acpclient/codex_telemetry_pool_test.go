package acpclient

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

func TestCodexTelemetryPoolLifecycle(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"shutdown", "idle", "startup failure", "one shot"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			home := t.TempDir()
			native := filepath.Join(dir, "codex")
			if err := os.WriteFile(native, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
				t.Fatal(err)
			}
			script := fmt.Sprintf("#!/bin/sh\n%s=1 %s=supported exec %q -test.run='^TestFakeACPAdapter$'\n", fakeAdapterEnv, resumeSupport, binary)
			if mode == "startup failure" {
				script = "#!/bin/sh\nexit 1\n"
			}
			if err := os.WriteFile(filepath.Join(dir, "codex-acp"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			idle := time.Minute
			if mode == "idle" {
				idle = 100 * time.Millisecond
			}
			pool := New(idle, logr.Discard())
			defer func() {
				if err := pool.Close(); err != nil {
					t.Error(err)
				}
			}()
			req := Prompt{
				Harness:      "Codex",
				NativePath:   native,
				Directory:    dir,
				Text:         "initial",
				FollowUp:     "follow up",
				Conversation: "chat",
				CodexTelemetry: &agent.CodexTelemetryTarget{
					Home:   home,
					Config: agent.CodexTelemetry{Endpoint: "http://127.0.0.1:4318"},
					Token:  strings.Repeat("ab", 32),
				},
			}
			if mode == "one shot" {
				req.Conversation = ""
			}
			result, err := pool.Run(ctx, req, func(Update) {}, nil)
			if mode == "startup failure" {
				if err == nil {
					t.Fatal("expected startup failure")
				}
				assertNoCodexProfiles(t, home)
				return
			}
			if err != nil || result.SessionReused {
				t.Fatalf("initial prompt failed: %v", err)
			}
			if mode == "one shot" {
				assertNoCodexProfiles(t, home)
				return
			}
			if mode == "idle" {
				deadline := time.Now().Add(5 * time.Second)
				for time.Now().Before(deadline) {
					profiles, err := filepath.Glob(filepath.Join(home, "ae-otel-*.config.toml"))
					if err != nil {
						t.Fatal(err)
					}
					if len(profiles) == 0 {
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
				t.Fatal("idle session retained profile")
			}
			before, err := filepath.Glob(filepath.Join(home, "ae-otel-*.config.toml"))
			if err != nil || len(before) != 1 {
				t.Fatal("expected one live profile")
			}
			again, err := pool.Run(ctx, req, func(Update) {}, nil)
			if err != nil || !again.SessionReused {
				t.Fatalf("expected pooled session reuse: %v", err)
			}
			after, err := filepath.Glob(filepath.Join(home, "ae-otel-*.config.toml"))
			if err != nil || len(after) != 1 || after[0] != before[0] {
				t.Fatal("profile changed during persistent session")
			}
			if err := pool.Close(); err != nil {
				t.Fatal(err)
			}
			assertNoCodexProfiles(t, home)
		})
	}
}

func assertNoCodexProfiles(t *testing.T, home string) {
	t.Helper()
	profiles, err := filepath.Glob(filepath.Join(home, "ae-otel-*.config.toml"))
	if err != nil || len(profiles) != 0 {
		t.Fatal("temporary telemetry profile remains")
	}
}
