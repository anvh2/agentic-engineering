package issues

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOversizedInstructionFilesReportsAncestorsAndHomeOnly(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	repo := filepath.Join(home, "src", "repo")
	worktree := filepath.Join(repo, ".worktrees", "issue")
	write := func(path string, size int) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, "AGENTS.md"), 146_434)                    // large, above the repository
	write(filepath.Join(home, ".claude", "CLAUDE.md"), 20_000)          // the user's own memory file
	write(filepath.Join(repo, "AGENTS.md"), 2_000)                      // small project file: fine
	write(filepath.Join(worktree, "AGENTS.md"), 40_000)                 // the worktree's own: meant to be loaded
	write(filepath.Join(root, "CLAUDE.md"), instructionFileThreshold-1) // just under the threshold
	got := oversizedInstructionFiles(worktree, home)
	var paths []string
	for _, f := range got {
		paths = append(paths, strings.TrimPrefix(f.Path, root))
		if f.EstimatedTokens != f.Bytes/4 {
			t.Errorf("token estimate = %d for %d bytes", f.EstimatedTokens, f.Bytes)
		}
	}
	want := []string{"/home/AGENTS.md", "/home/.claude/CLAUDE.md"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("oversized = %v, want %v", paths, want)
	}
	text := instructionWarning(got[0], home)
	if !strings.HasPrefix(text, "~/AGENTS.md is 143 KB") || !strings.Contains(text, "does not edit it") {
		t.Fatalf("warning = %q", text)
	}
}

func TestOversizedInstructionFilesIgnoresSymlinks(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(t.TempDir(), "big.md")
	if err := os.WriteFile(target, []byte(strings.Repeat("x", 50_000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, "AGENTS.md")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if got := oversizedInstructionFiles(filepath.Join(home, "work"), home); len(got) != 0 {
		t.Fatalf("a symlink must not be followed: %+v", got)
	}
}
