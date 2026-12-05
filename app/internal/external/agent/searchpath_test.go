package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeShell(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shell")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHarnessSearchPathClaudeUsesTheApplicationPath(t *testing.T) {
	t.Setenv("SHELL", fakeShell(t, `printf /should/not/be/used`))
	got, err := HarnessSearchPath(context.Background(), Claude, time.Second)
	if err != nil || got != ResolvedPATH() {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestHarnessSearchPathCodexFollowsTheLoginShell(t *testing.T) {
	// path_helper-style reordering: the system toolchain moves to the front.
	t.Setenv("SHELL", fakeShell(t, `[ "$1" = -lc ] || exit 2; printf '/usr/local/go/bin:%s' "$PATH"`))
	got, err := HarnessSearchPath(context.Background(), Codex, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "/usr/local/go/bin:") || got == ResolvedPATH() {
		t.Fatalf("login shell order not reflected: %q", got)
	}
}

func TestHarnessSearchPathNeverSubstitutesTheApplicationPath(t *testing.T) {
	cases := map[string]string{
		"shell fails":  `exit 3`,
		"empty path":   `printf ''`,
		"output limit": `yes x | head -c 200000`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("SHELL", fakeShell(t, body))
			got, err := HarnessSearchPath(context.Background(), Codex, 5*time.Second)
			if err == nil || got != "" {
				t.Fatalf("got %q err %v", got, err)
			}
		})
	}
	t.Run("relative shell", func(t *testing.T) {
		t.Setenv("SHELL", "zsh")
		if _, err := HarnessSearchPath(context.Background(), Codex, time.Second); err == nil {
			t.Fatal("a relative shell must not be executed")
		}
	})
}
