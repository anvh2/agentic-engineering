package workspace

import (
	"path/filepath"
	"testing"
)

func TestWorktreeCollectorsNamesJestAndVitestUnlessTheyIgnoreWorktrees(t *testing.T) {
	names := func(root string) []string {
		var out []string
		for _, r := range WorktreeCollectors(root) {
			out = append(out, r.Name)
		}
		return out
	}
	both := t.TempDir()
	writeFiles(t, both, map[string]string{"package.json": `{"devDependencies":{"jest":"^29","vitest":"^2"}}`})
	if got := names(both); len(got) != 2 || got[0] != "Jest" || got[1] != "Vitest" {
		t.Fatalf("runners = %v, want Jest and Vitest", got)
	}
	configured := t.TempDir()
	writeFiles(t, configured, map[string]string{
		"package.json":     `{"scripts":{"test":"vitest run"},"jest":{"testPathIgnorePatterns":["<rootDir>/.worktrees/"]}}`,
		"vitest.config.ts": "export default { test: { exclude: ['**/.worktrees/**'] } }\n",
	})
	if got := names(configured); len(got) != 0 {
		t.Fatalf("runners that already ignore .worktrees = %v, want none", got)
	}
	jestFile := t.TempDir()
	writeFiles(t, jestFile, map[string]string{"package.json": `{}`, "jest.config.js": "module.exports = {}\n"})
	if got := names(jestFile); len(got) != 1 || got[0] != "Jest" {
		t.Fatalf("a jest.config without .worktrees = %v, want Jest", got)
	}
	if got := names(filepath.Join(t.TempDir(), "missing")); len(got) != 0 {
		t.Fatalf("a folder without package.json = %v", got)
	}
}
