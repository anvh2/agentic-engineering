package workspace

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSiblingRefsNameTheFoldersBuildFilesPointAt(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "app")
	writeFiles(t, root, map[string]string{
		"go.mod":                "module example.com/app\n\ngo 1.22\n\nreplace (\n\texample.com/lib => ../lib\n\texample.com/x v1.0.0 => example.com/y v1.0.0\n)\n",
		"tools/go.mod":          "module example.com/app/tools\n\ngo 1.22\n\nreplace example.com/gen => ../../gen/sub\n",
		"web/package.json":      `{"dependencies":{"ui":"file:../../ui","left":"^1.0.0"},"devDependencies":{"kit":"link:../../kit"}}`,
		"package.json":          `{"dependencies":{"self":"file:./packages/self","far":"file:../../outside"}}`,
		"node_modules/x/go.mod": "module example.com/nm\n\nreplace example.com/z => ../hidden\n",
	})
	got := siblingRefs(root)
	if want := []string{"gen", "kit", "lib", "ui"}; !slices.Equal(got, want) {
		t.Fatalf("siblingRefs = %v, want %v", got, want)
	}
}

// QA-009: with only app in the issue's scope, ../lib from app's worktree
// reaches the canonical lib checkout; once lib is in scope too, it reaches
// lib's issue worktree instead.
func TestAWorktreeReachesItsReferencedSiblingWhetherOrNotItIsInScope(t *testing.T) {
	ctx := context.Background()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{}
	for name, files := range map[string]map[string]string{
		"app":       {"go.mod": "module example.com/app\n\ngo 1.22\n\nreplace example.com/lib => ../lib\n"},
		"lib":       {"go.mod": "module example.com/lib\n\ngo 1.22\n", "README.md": "lib\n"},
		"unrelated": {"README.md": "x\n"},
	} {
		repo, _ := fixtureRepository(t, files)
		paths[name] = filepath.Join(parent, name)
		if err := os.Rename(repo.Path, paths[name]); err != nil {
			t.Fatal(err)
		}
	}
	alone, err := Create(ctx, Repository{Name: "app", Path: paths["app"]}, "ae-alone")
	if err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(filepath.Join(alone.Dir, "..", "lib")); err != nil || target != paths["lib"] {
		t.Fatalf("../lib from an app-only issue = %q, %v; want the canonical lib checkout", target, err)
	}
	if _, err := os.Lstat(filepath.Join(alone.Dir, "..", "unrelated")); !os.IsNotExist(err) {
		t.Fatalf("a folder no build file names must not be linked: %v", err)
	}

	app, err := Create(ctx, Repository{Name: "app", Path: paths["app"]}, "ae-both")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := Create(ctx, Repository{Name: "lib", Path: paths["lib"]}, "ae-both")
	if err != nil {
		t.Fatal(err)
	}
	if err := LinkSiblings([]Checkout{app, lib}); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(filepath.Join(app.Dir, "..", "lib")); err != nil || target != lib.Dir {
		t.Fatalf("../lib with lib in scope = %q, %v; want lib's issue worktree %s", target, err, lib.Dir)
	}
	container := filepath.Dir(alone.Dir)
	if err := Discard(ctx, alone); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(container); !os.IsNotExist(err) {
		t.Fatalf("the link to the canonical sibling stays after Discard: %v", err)
	}
	if _, err := os.Stat(filepath.Join(paths["lib"], "README.md")); err != nil {
		t.Fatalf("discarding the worktree touched the canonical sibling: %v", err)
	}
}
