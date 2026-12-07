//go:build agentmock

package mockisolation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	"github.com/anvh2/agentic-engineering/app/internal/service/chat"
)

// tripwire installs executables named like every native entry point. Running any
// of them leaves a marker, which fails the test.
func tripwire(t *testing.T) (dir string) {
	t.Helper()
	dir = t.TempDir()
	marker := filepath.Join(dir, "invoked")
	script := "#!/bin/sh\necho \"$0 $*\" >> '" + marker + "'\nexit 0\n"
	for _, name := range []string{"claude", "codex", "claude-agent-acp", "codex-acp", "osascript"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			t.Fatalf("install tripwire %s: %v", name, err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Cleanup(func() {
		if calls, err := os.ReadFile(marker); err == nil {
			t.Errorf("a native entry point was executed:\n%s", calls)
		} else if !os.IsNotExist(err) {
			t.Errorf("read tripwire marker: %v", err)
		}
	})
	return dir
}

func TestEveryLaunchPathRefusesInMockBuilds(t *testing.T) {
	dir := tripwire(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	spec := func(kind agent.Kind, name string) agent.TurnSpec {
		return agent.TurnSpec{
			Binary:       agent.Binary{Kind: kind, Path: filepath.Join(dir, name)},
			Workdir:      dir,
			Prompt:       "do not run",
			MCPURL:       "http://127.0.0.1:1/mcp",
			Token:        "token",
			SessionID:    "session",
			NewSessionID: "00000000-0000-4000-8000-000000000001",
		}
	}
	credential := func(string) (string, error) { return "credential", nil }
	discard := func(agent.Event) {}
	pool := acpclient.New(time.Minute, logr.Discard())
	t.Cleanup(func() {
		if err := pool.Close(); err != nil {
			t.Errorf("close pool: %v", err)
		}
	})
	console := chat.New(chat.Config{Timeout: 10 * time.Second, CacheDir: t.TempDir()}, logr.Discard(), pool)

	cases := map[string]func() error{
		"process runner": func() error {
			_, err := agent.RunProcess(ctx, agent.ProcessSpec{Path: filepath.Join(dir, "claude"), Dir: dir})
			return err
		},
		"claude turn": func() error {
			_, err := agent.ClaudeAdapter{}.Run(ctx, spec(agent.Claude, "claude"), discard)
			return err
		},
		"codex turn": func() error {
			_, err := agent.CodexAdapter{}.Run(ctx, spec(agent.Codex, "codex"), discard)
			return err
		},
		"persistent claude": func() error {
			adapter := &agent.PersistentClaude{Credential: credential}
			_, err := adapter.Run(ctx, spec(agent.Claude, "claude"), discard)
			return err
		},
		"persistent codex": func() error {
			adapter := &agent.PersistentCodex{Credential: credential}
			_, err := adapter.Run(ctx, spec(agent.Codex, "codex"), discard)
			return err
		},
		"direct chat over the production pool": func() error {
			request := acpclient.Prompt{
				Harness:    "Claude",
				NativePath: filepath.Join(dir, "claude"),
				Directory:  dir,
				Text:       "do not run",
			}
			_, err := pool.Run(ctx, request, func(acpclient.Update) {}, nil)
			return err
		},
		"adapter handshake probe": func() error {
			launch := acpadapter.Launch{Executable: filepath.Join(dir, "claude-agent-acp")}
			return acpclient.Probe(ctx, "Claude", filepath.Join(dir, "claude"), launch)
		},
		"open terminal": func() error {
			return console.OpenTerminal(ctx, "Claude", filepath.Join(dir, "claude"), dir)
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			if err := run(); !errors.Is(err, agent.ErrMockBuild) {
				t.Fatalf("error = %v, want the mock-build refusal", err)
			}
		})
	}
}

func TestDiscoveryAndLegacyChatNeverRunTheCLI(t *testing.T) {
	dir := tripwire(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, harness := range []string{"Claude", "Codex"} {
		binary := filepath.Join(dir, "claude")
		status := discovery.Scan(ctx, harness, binary)
		if status.Version != "agentmock" || status.Path == binary {
			t.Fatalf("%s scan = %+v, want the scripted status", harness, status)
		}
		if _, err := discovery.ListModels(ctx, harness, binary); err != nil {
			t.Fatalf("%s models: %v", harness, err)
		}
	}
	legacy := chat.New(chat.Config{Timeout: 10 * time.Second, CacheDir: t.TempDir(), Legacy: true}, logr.Discard(), nil)
	result := legacy.RunPrompt(ctx, chat.Prompt{
		Harness:    "Claude",
		BinaryPath: filepath.Join(dir, "claude"),
		Directory:  dir,
		Text:       "do not run",
	}, chat.Events{})
	if result.Error == "" {
		t.Fatalf("legacy chat succeeded: %+v", result)
	}
}
