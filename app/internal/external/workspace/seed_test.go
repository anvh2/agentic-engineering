package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSeedDependenciesClonesOnlyWhereTheLockfilesMatch(t *testing.T) {
	canonical, worktree := t.TempDir(), t.TempDir()
	writeFiles(t, canonical, map[string]string{
		"package.json":                         `{"dependencies":{"left":"1"}}`,
		"package-lock.json":                    "lock-a",
		"node_modules/left/index.js":           "module.exports = 1",
		"web/package.json":                     `{}`,
		"web/package-lock.json":                "lock-b",
		"web/node_modules/right/index.js":      "",
		"tools/package.json":                   `{}`,
		"tools/node_modules/unlocked/index.js": "",
		"site/package.json":                    `{}`,
		"site/package-lock.json":               "lock-c",
	})
	writeFiles(t, worktree, map[string]string{
		"package.json":           `{"dependencies":{"left":"1"}}`,
		"package-lock.json":      "lock-a",
		"web/package.json":       `{}`,
		"web/package-lock.json":  "lock-b-changed",
		"tools/package.json":     `{}`,
		"site/package.json":      `{}`,
		"site/package-lock.json": "lock-c",
	})
	var cloned [][2]string
	defer func(original func(context.Context, string, string) error) { cloneTree = original }(cloneTree)
	cloneTree = func(_ context.Context, src, dst string) error {
		cloned = append(cloned, [2]string{src, dst})
		return os.CopyFS(dst, os.DirFS(src))
	}

	got := SeedDependencies(context.Background(), canonical, worktree)
	// web: lockfile differs; tools: no lockfile; site: nothing installed.
	if !slices.Equal(got, []string{"."}) {
		t.Fatalf("seeded %v; want only the root", got)
	}
	if len(cloned) != 1 || cloned[0] != [2]string{filepath.Join(canonical, "node_modules"), filepath.Join(worktree, "node_modules")} {
		t.Fatalf("clones = %v", cloned)
	}
	if _, err := os.Stat(filepath.Join(worktree, "node_modules", "left", "index.js")); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"web", "tools", "site"} {
		if _, err := os.Lstat(filepath.Join(worktree, dir, "node_modules")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s/node_modules was seeded: %v", dir, err)
		}
	}

	// A second call leaves an installed tree alone.
	if again := SeedDependencies(context.Background(), canonical, worktree); len(again) != 0 {
		t.Fatalf("second seed = %v", again)
	}
}

func TestSeedDependenciesLeavesNothingBehindWhenCloningFails(t *testing.T) {
	canonical, worktree := t.TempDir(), t.TempDir()
	writeFiles(t, canonical, map[string]string{"package.json": "{}", "package-lock.json": "lock", "node_modules/a/index.js": ""})
	writeFiles(t, worktree, map[string]string{"package.json": "{}", "package-lock.json": "lock"})
	defer func(original func(context.Context, string, string) error) { cloneTree = original }(cloneTree)
	cloneTree = func(_ context.Context, _, dst string) error {
		_ = os.MkdirAll(filepath.Join(dst, "partial"), 0o755)
		return errors.New("file system cannot clone")
	}
	if got := SeedDependencies(context.Background(), canonical, worktree); len(got) != 0 {
		t.Fatalf("seeded %v after a failed clone", got)
	}
	if _, err := os.Lstat(filepath.Join(worktree, "node_modules")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a failed clone left node_modules: %v", err)
	}
}

// TestSeedDependenciesClonesWithoutSharingFiles runs the real clone where the
// file system supports it (APFS on macOS; a reflink file system on Linux) and
// checks that a write in the worktree leaves the canonical checkout unchanged.
func TestSeedDependenciesClonesWithoutSharingFiles(t *testing.T) {
	canonical, worktree := t.TempDir(), t.TempDir()
	writeFiles(t, canonical, map[string]string{"package.json": "{}", "package-lock.json": "lock", "node_modules/a/index.js": "original"})
	writeFiles(t, worktree, map[string]string{"package.json": "{}", "package-lock.json": "lock"})
	if err := cloneTree(context.Background(), filepath.Join(canonical, "node_modules"), filepath.Join(t.TempDir(), "probe")); err != nil {
		if runtime.GOOS == "darwin" {
			t.Fatalf("APFS clone failed: %v", err)
		}
		t.Skipf("this file system cannot clone: %v", err)
	}
	if got := SeedDependencies(context.Background(), canonical, worktree); !slices.Equal(got, []string{"."}) {
		t.Fatalf("seeded %v", got)
	}
	seeded := filepath.Join(worktree, "node_modules", "a", "index.js")
	if err := os.WriteFile(seeded, []byte("changed in the worktree"), 0o644); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(canonical, "node_modules", "a", "index.js"))
	if err != nil || string(original) != "original" {
		t.Fatalf("canonical file = %q, %v; a worktree write reached it", original, err)
	}
}
