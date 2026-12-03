package issues

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEnvironmentPreflightRejectsUnsupportedNodeBeforeInference(t *testing.T) {
	dir, tools := t.TempDir(), t.TempDir()
	for name, body := range map[string]string{"node": "#!/bin/sh\necho v20.0.0\n", "npm": "#!/bin/sh\nexit 0\n"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"test":"node --experimental-strip-types --test"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := environmentCheck(context.Background(), dir, tools, time.Second); err == nil {
		t.Fatal("unsupported Node accepted")
	}
	if err := os.WriteFile(filepath.Join(tools, "node"), []byte("#!/bin/sh\necho v22.14.0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := environmentCheck(context.Background(), dir, tools, time.Second); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, ".ae-preflight-*"))
	if err != nil || len(files) != 0 {
		t.Fatalf("probe leaked: %v %v", files, err)
	}
}

func TestNodeRequirements(t *testing.T) {
	for _, tc := range []struct {
		version, requirement string
		ok                   bool
	}{
		{"v22.14.0", ">=22", true}, {"v20.1.0", ">=22", false}, {"v22.14.0", "^22.0.0", true},
		{"v22.14.0", ">=20 <23", true}, {"v24.1.0", ">=20 <23", false}, {"v22.14.0", "20 || 22", true},
		{"v22.14.0", "banana", false}, {"v22.14.0", "~22.13.0", false},
	} {
		if got := checkNodeEngine(tc.version, tc.requirement) == nil; got != tc.ok {
			t.Errorf("%s %s: %v", tc.version, tc.requirement, got)
		}
	}
}

// An isolated worktree is created inside its repository, and node_modules is not
// tracked, so the check must find the repository's install from the worktree.
func TestDependenciesAreFoundInTheRepositoryAboveAnIsolatedWorktree(t *testing.T) {
	repo := t.TempDir()
	worktree := filepath.Join(repo, ".worktrees", "ae-issue-assignee")
	if err := os.MkdirAll(worktree, 0o700); err != nil {
		t.Fatal(err)
	}
	if dependenciesInstalled(worktree) {
		t.Fatal("no install exists yet; the system temp directory must not count")
	}
	if err := os.MkdirAll(filepath.Join(repo, "node_modules"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !dependenciesInstalled(worktree) {
		t.Fatal("the repository's node_modules is visible to Node from its worktree")
	}
	tools := t.TempDir()
	for name, body := range map[string]string{"node": "#!/bin/sh\necho v22.14.0\n", "npm": "#!/bin/sh\nexit 0\n"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(worktree, "package.json"), []byte(`{"devDependencies":{"typescript":"5.7.3"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := environmentCheck(context.Background(), worktree, tools, 10*time.Second); err != nil {
		t.Fatalf("a declared dependency installed in the repository must pass preflight: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(repo, "node_modules")); err != nil {
		t.Fatal(err)
	}
	if err := environmentCheck(context.Background(), worktree, tools, 10*time.Second); err == nil {
		t.Fatal("declared dependencies with no install anywhere must still be rejected before inference")
	}
}
