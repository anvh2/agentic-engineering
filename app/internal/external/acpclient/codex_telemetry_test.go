package acpclient

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

func TestCodexACPLauncher(t *testing.T) {
	home := t.TempDir()
	native := filepath.Join(t.TempDir(), "codex 'mock'")
	if err := os.WriteFile(native, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	target := agent.CodexTelemetryTarget{
		Home:   home,
		Config: agent.CodexTelemetry{Endpoint: "http://127.0.0.1:4318"},
		Token:  strings.Repeat("ab", 32),
	}
	env := map[string]string{"PATH": "/usr/bin:/bin"}
	cleanup, err := configureProcess(t, "Codex", native, env, &target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	})
	if env["CODEX_HOME"] != home || env["PATH"] != "/usr/bin:/bin" {
		t.Fatal("unexpected child environment")
	}
	launcher := env["CODEX_PATH"]
	var profile string
	for i := 0; i < 2; i++ {
		output, err := exec.CommandContext(t.Context(), launcher, "app-server", "argument with spaces", "$literal").Output()
		if err != nil {
			t.Fatal(err)
		}
		args := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")
		if len(args) != 5 || args[0] != "--profile" || args[2] != "app-server" ||
			args[3] != "argument with spaces" || args[4] != "$literal" {
			t.Fatal("launcher did not preserve arguments")
		}
		if strings.Contains(string(output), target.Token) {
			t.Fatal("credential exposed in arguments")
		}
		if i == 0 {
			profile = args[1]
		} else if profile != args[1] {
			t.Fatal("profile changed during launcher lifetime")
		}
	}
	path := filepath.Join(home, profile+".config.toml")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{path, filepath.Dir(launcher)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("temporary artifact remains")
		}
	}
}

func TestCodexACPLauncherDisabled(t *testing.T) {
	env := map[string]string{"PATH": "/bin"}
	cleanup, err := configureProcess(t, "Claude", "", env, nil)
	if err != nil || len(env) != 1 || env["PATH"] != "/bin" {
		t.Fatal("disabled telemetry changed environment")
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
}

func TestCodexACPLauncherRejectsInvalidInput(t *testing.T) {
	home := t.TempDir()
	native := filepath.Join(home, "codex")
	if err := os.WriteFile(native, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	target := agent.CodexTelemetryTarget{
		Home:   home,
		Config: agent.CodexTelemetry{Endpoint: "http://127.0.0.1:4318"},
		Token:  strings.Repeat("ab", 32),
	}
	for _, tc := range []struct {
		name  string
		path  string
		token string
	}{
		{"Claude", native, target.Token},
		{"Codex", "relative", target.Token},
		{"Codex", filepath.Join(home, "missing"), target.Token},
		{"Codex", native, "invalid"},
	} {
		cfg := target
		cfg.Token = tc.token
		env := map[string]string{}
		cleanup, err := configureProcess(t, tc.name, tc.path, env, &cfg)
		if err == nil || cleanup != nil || len(env) != 0 {
			t.Fatal("invalid configuration accepted")
		}
	}
	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 1 {
		t.Fatal("failed configuration left artifacts")
	}
}

// configureProcess configures a leased launcher and closes the lease when the test ends.
func configureProcess(t *testing.T, name, nativePath string, env map[string]string, target *agent.CodexTelemetryTarget) (func() error, error) {
	t.Helper()
	lease, cleanup, err := configureLeasedCodexProcess(name, nativePath, env, target)
	if lease != nil {
		t.Cleanup(func() { _ = lease.Close() })
	}
	return cleanup, err
}
