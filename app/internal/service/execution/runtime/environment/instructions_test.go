package environment

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only files a harness rule loads are reported. AEP-08 Attempt 2 warned about
// a 143 KB ~/AGENTS.md that neither Claude Code nor Codex loads for a worktree.
func TestOversizedInstructionFilesFollowsHarnessLoadingRules(t *testing.T) {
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
	write(filepath.Join(home, "AGENTS.md"), 146_434)                    // no rule loads it: Claude ignores AGENTS.md, Codex stops at the repository root
	write(filepath.Join(repo, "AGENTS.md"), 60_000)                     // above the worktree root: out of Codex scope
	write(filepath.Join(repo, "CLAUDE.md"), 30_000)                     // Claude reads CLAUDE.md in parent directories
	write(filepath.Join(home, ".claude", "CLAUDE.md"), 20_000)          // the user's own Claude memory file
	write(filepath.Join(home, ".codex", "AGENTS.md"), 18_000)           // Codex global instructions
	write(filepath.Join(worktree, "CLAUDE.md"), 40_000)                 // the worktree's own: meant to be loaded
	write(filepath.Join(root, "CLAUDE.md"), instructionFileThreshold-1) // just under the threshold
	got := oversizedInstructionFiles(worktree, home)
	var paths []string
	for _, f := range got {
		paths = append(paths, strings.TrimPrefix(f.Path, root))
		if f.EstimatedTokens != f.Bytes/4 {
			t.Errorf("token estimate = %d for %d bytes", f.EstimatedTokens, f.Bytes)
		}
	}
	want := []string{"/home/src/repo/CLAUDE.md", "/home/.claude/CLAUDE.md", "/home/.codex/AGENTS.md"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("oversized = %v, want %v", paths, want)
	}
	text := instructionWarning(got[0], home)
	for _, part := range []string{"~/src/repo/CLAUDE.md is 29 KB", ruleClaudeAncestor, "whether one did is not observed", "does not edit it"} {
		if !strings.Contains(text, part) {
			t.Fatalf("warning %q lacks %q", text, part)
		}
	}
	if strings.Contains(text, "every session") {
		t.Fatalf("the warning must not claim the file is loaded: %q", text)
	}
}

func TestOversizedInstructionFilesIgnoresSymlinks(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(t.TempDir(), "big.md")
	if err := os.WriteFile(target, []byte(strings.Repeat("x", 50_000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, ".claude", "CLAUDE.md")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if got := oversizedInstructionFiles(filepath.Join(home, "work"), home); len(got) != 0 {
		t.Fatalf("a symlink must not be followed: %+v", got)
	}
}
