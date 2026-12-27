package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestRepoHelpNamesTheNativeToolsFirst(t *testing.T) {
	for _, args := range [][]string{{"repo", "--help"}, {"repo", "map", "--help"}, {"repo", "nav", "--help"}, {"repo", "nav", "help"}} {
		exit, stdout, _ := runWith(nil, args...)
		if exit != ExitOK || !strings.Contains(stdout, "Usage:") || !strings.Contains(stdout, "rg") {
			t.Errorf("%v: exit %d, %q", args, exit, stdout)
		}
	}
	for _, args := range [][]string{{"repo", "--help"}, {"repo", "nav", "--help"}} {
		if _, stdout, _ := runWith(nil, args...); !strings.Contains(stdout, "LSP tool") {
			t.Errorf("%v does not name the LSP tool", args)
		}
	}
	if _, stdout, _ := runWith(nil, "--help"); !strings.Contains(stdout, "repo ") || !slices.Contains(Commands, "repo") {
		t.Error("the root usage or the command list omits repo")
	}
}

func TestRepoUsageErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	cases := map[string][]string{
		"no command":          {"repo"},
		"unknown command":     {"repo", "index"},
		"map argument":        {"repo", "map", "."},
		"map outside git":     {"repo", "map"},
		"map over the limit":  {"repo", "map", "--max-bytes", "40000"},
		"map unknown flag":    {"repo", "map", "--all"},
		"no operation":        {"repo", "nav"},
		"unknown operation":   {"repo", "nav", "rename", "a.go:1:1"},
		"missing target":      {"repo", "nav", "definition"},
		"extra argument":      {"repo", "nav", "symbols", "a.go", "b.go"},
		"query and file":      {"repo", "nav", "symbols", "a.go", "--query", "x"},
		"query on references": {"repo", "nav", "references", "a.go:1:1", "--query", "x"},
		"outside git":         {"repo", "nav", "symbols", "a.go"},
	}
	for name, args := range cases {
		if exit, _, stderr := runWith(nil, args...); exit != ExitUsage {
			t.Errorf("%s: exit %d, %q", name, exit, stderr)
		}
	}
}

func TestRepoMapCoversTheIssuesWorktreesWithoutAntra(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	first, second, other := newRepository(t), newRepository(t), newRepository(t)
	if err := os.WriteFile(filepath.Join(second, "new.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(other)
	env := map[string]string{models.WorktreesEnv: first + string(os.PathListSeparator) + second}

	exit, stdout, stderr := runWith(env, "repo", "map")
	if exit != ExitOK {
		t.Fatalf("exit %d: %s", exit, stderr)
	}
	for _, want := range []string{"worktree " + first + "\n", "worktree " + second + "\n", "untracked new.txt", "branch main"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the map omits %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, other) {
		t.Errorf("the map shows a repository that is not part of the issue:\n%s", stdout)
	}

	type sections struct {
		Worktrees []struct {
			Root  string `json:"root"`
			Files int    `json:"files"`
		} `json:"worktrees"`
	}
	exit, stdout, _ = runWith(env, "repo", "map", "--dir", other, "--json")
	var result sections
	if err := json.Unmarshal([]byte(stdout), &result); err != nil || exit != ExitOK {
		t.Fatalf("exit %d, %v: %q", exit, err, stdout)
	}
	if len(result.Worktrees) != 1 || result.Worktrees[0].Root != other || result.Worktrees[0].Files != 1 {
		t.Fatalf("--dir does not replace the default list: %+v", result)
	}

	exit, stdout, _ = runWith(nil, "repo", "map")
	if exit != ExitOK || !strings.Contains(stdout, "worktree "+other+"\n") {
		t.Fatalf("without a list the current worktree is mapped: exit %d, %q", exit, stdout)
	}
}

func TestRepoNavigationRunsTheProviderWithoutAntrasTokens(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root := newRepository(t)
	for name, content := range map[string]string{"go.mod": "module a\n", "a.go": "package a\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bin := t.TempDir()
	seen := filepath.Join(bin, "env")
	script := "#!/bin/sh\nenv > '" + seen + "'\nenv >&2\nif [ \"$1\" = references ]; then exit 2; fi\necho 'A Function 1:1-1:2'\n"
	if err := os.WriteFile(filepath.Join(bin, "gopls"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	const secret = "antra-secret-value"
	for _, name := range []string{envToken, envSocket, "AE_TOKEN"} {
		t.Setenv(name, secret)
	}
	t.Chdir(root)
	env := map[string]string{envToken: secret, envSocket: secret}

	var output []string
	exit, stdout, stderr := runWith(env, "repo", "nav", "symbols", "a.go")
	if exit != ExitOK || !strings.Contains(stdout, "a.go:1:1-1:2 Function A") {
		t.Fatalf("symbols: exit %d, %q, %q", exit, stdout, stderr)
	}
	output = append(output, stdout, stderr)

	exit, stdout, stderr = runWith(env, "repo", "nav", "references", "a.go:1:9", "--json")
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil || exit != ExitFailure || envelope.Error.Code != CodeUnavailable {
		t.Fatalf("a failing provider: exit %d, %q", exit, stdout)
	}
	output = append(output, stdout, stderr)

	provider, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	output = append(output, string(provider))
	// The failing provider printed its environment on stderr, which the error
	// quotes, so the scan covers it.
	for _, text := range output {
		if strings.Contains(text, secret) {
			t.Fatalf("a token is in the output or the provider's environment:\n%s", text)
		}
	}
}
