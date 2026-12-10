package workspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// submoduleFixture is a worktree of a repository with one submodule, lib.
type submoduleFixture struct {
	*testing.T
	root     string
	checkout Checkout
	commit   string // the commit recorded for lib
}

func newSubmoduleFixture(t *testing.T) *submoduleFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &submoduleFixture{T: t, root: root}
	f.sh(root, `mkdir seed repo; cd seed; git init -q; echo '* filter=planted' > .gitattributes; echo one > file; git add -A; git commit -qm seed
cd ../repo; git init -q; echo a > a; git update-index --add --cacheinfo 160000,$(git -C ../seed rev-parse HEAD),lib
printf '[submodule "lib"]\n\tpath = lib\n\turl = ./lib\n\tignore = none\n' > .gitmodules; git add a .gitmodules; git commit -qm base; mkdir lib`)
	f.commit = f.sh(root+"/seed", "git rev-parse HEAD")
	if f.checkout, err = Create(t.Context(), Repository{ID: "repo", Name: "repo", Path: root + "/repo"}, "task"); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *submoduleFixture) sh(dir, script string) string {
	f.Helper()
	cmd := exec.Command("/bin/sh", "-ec", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@localhost",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@localhost")
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.Fatalf("%s: %v: %s", script, err, out)
	}
	return strings.TrimSpace(string(out))
}

// populate initializes the submodule at its recorded commit.
func (f *submoduleFixture) populate() {
	f.Helper()
	f.sh(f.checkout.Dir, "rm -rf lib; cp -R '"+f.root+"/seed' lib")
}

// entry returns what a tree records at path.
func (f *submoduleFixture) entry(tree, path string) string {
	f.Helper()
	return f.sh(f.checkout.Dir, "git ls-tree "+tree+" -- "+path)
}

// A submodule's metadata is written by the participant, so what it configures
// must never run in the application.
func TestSubmoduleConfigurationIsNeverRun(t *testing.T) {
	for _, content := range []struct{ name, change string }{
		{"changed", "echo two > file"},
		{"touched", "touch -t 203001010000 file"},
	} {
		t.Run(content.name, func(t *testing.T) {
			f := newSubmoduleFixture(t)
			marker := filepath.Join(f.root, "ran")
			ctx := t.Context()
			for name, inspect := range map[string]func() error{
				"Tree":         func() error { _, err := f.checkout.Tree(ctx); return err },
				"Capture":      func() error { _, err := f.checkout.Capture(ctx, "snapshot"); return err },
				"VerifyClean":  func() error { return f.checkout.VerifyClean(ctx) },
				"VerifyReview": func() error { return f.checkout.VerifyReview(ctx, f.checkout.Base) },
				"Show":         func() error { return f.checkout.Show(ctx, f.checkout.Base) },
				"BindCurrent": func() error {
					_, err := BindCurrent(ctx, Repository{ID: "w", Name: "w", Path: f.checkout.Dir})
					return err
				},
				"Discard": func() error { return Discard(ctx, f.checkout) },
			} {
				f.populate()
				f.sh(f.checkout.Dir+"/lib", `git config filter.planted.clean "touch '`+marker+`'; cat"
git config filter.planted.smudge "touch '`+marker+`'; cat"; git config core.fsmonitor "touch '`+marker+`'"
git config diff.external "touch '`+marker+`'"; printf '#!/bin/sh\ntouch "%s"\n' '`+marker+`' > .git/hooks/post-checkout; chmod +x .git/hooks/post-checkout
`+content.change+`; rm -f '`+marker+`'`)
				err := inspect()
				if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
					t.Errorf("%s ran a program the submodule configured (result %v)", name, err)
				}
				if name != "Tree" && name != "Capture" && content.name == "changed" && err == nil {
					t.Errorf("%s accepted changed submodule files", name)
				}
			}
		})
	}
}

func TestSubmodulesAreCapturedExactly(t *testing.T) {
	ctx := t.Context()
	recorded := func(f *submoduleFixture, commit string) string { return "160000 commit " + commit + "\tlib" }
	capture := func(f *submoduleFixture) Snapshot {
		f.Helper()
		snapshot, err := f.checkout.Capture(ctx, "snapshot")
		if err != nil {
			f.Fatal(err)
		}
		return snapshot
	}
	t.Run("not initialized", func(t *testing.T) {
		f := newSubmoduleFixture(t)
		if err := f.checkout.VerifyClean(ctx); err != nil {
			t.Fatal(err)
		}
		if s := capture(f); s.Changed() || f.entry(s.Tree, "lib") != recorded(f, f.commit) {
			t.Fatalf("snapshot = %+v", s)
		}
	})
	t.Run("initialized and unchanged", func(t *testing.T) {
		f := newSubmoduleFixture(t)
		f.populate()
		if err := f.checkout.VerifyClean(ctx); err != nil {
			t.Fatal(err)
		}
		if s := capture(f); s.Changed() {
			t.Fatalf("files = %+v", s.Files)
		}
	})
	t.Run("new commit", func(t *testing.T) {
		f := newSubmoduleFixture(t)
		f.populate()
		next := f.sh(f.checkout.Dir+"/lib", "echo two > file; git commit -qam two; git rev-parse HEAD")
		if err := f.checkout.VerifyClean(ctx); !errors.Is(err, ErrDirty) {
			t.Fatalf("VerifyClean = %v, want ErrDirty", err)
		}
		s := capture(f)
		if len(s.Files) != 1 || s.Files[0].Path != "lib" || f.entry(s.Tree, "lib") != recorded(f, next) {
			t.Fatalf("files = %+v, entry %q", s.Files, f.entry(s.Tree, "lib"))
		}
	})
	t.Run("untracked file inside", func(t *testing.T) {
		f := newSubmoduleFixture(t)
		f.populate()
		f.sh(f.checkout.Dir+"/lib", "echo extra > extra")
		if err := f.checkout.VerifyClean(ctx); !errors.Is(err, ErrDirty) {
			t.Fatalf("VerifyClean = %v, want ErrDirty", err)
		}
	})
	t.Run("removed", func(t *testing.T) {
		f := newSubmoduleFixture(t)
		f.sh(f.checkout.Dir, "rmdir lib")
		if s := capture(f); f.entry(s.Tree, "lib") != "" {
			t.Fatalf("entry = %q", f.entry(s.Tree, "lib"))
		}
	})
	t.Run("replaced by a file", func(t *testing.T) {
		f := newSubmoduleFixture(t)
		f.sh(f.checkout.Dir, "rmdir lib; echo file > lib")
		if s := capture(f); !strings.HasPrefix(f.entry(s.Tree, "lib"), "100644 blob ") {
			t.Fatalf("entry = %q", f.entry(s.Tree, "lib"))
		}
	})
	t.Run("added repository", func(t *testing.T) {
		f := newSubmoduleFixture(t)
		f.sh(f.checkout.Dir, "cp -R '"+f.root+"/seed' other; echo changed > a")
		s := capture(f)
		if f.entry(s.Tree, "other") != "160000 commit "+f.commit+"\tother" || len(s.Files) != 2 {
			t.Fatalf("files = %+v, entry %q", s.Files, f.entry(s.Tree, "other"))
		}
	})
}

// A submodule can contain submodules, whose files Git also compares only by
// running a command inside them.
func TestNestedSubmodulesAreVerified(t *testing.T) {
	nested := func(t *testing.T) *submoduleFixture {
		f := newSubmoduleFixture(t)
		// lib records the seed repository again at inner, and is recorded itself
		// at that commit. Both are initialized.
		f.populate()
		f.commit = f.sh(f.checkout.Dir+"/lib", `git update-index --add --cacheinfo 160000,`+f.commit+`,inner
git commit -qm inner; cp -R '`+f.root+`/seed' inner; git rev-parse HEAD`)
		f.sh(f.checkout.Dir, "git update-index --cacheinfo 160000,"+f.commit+",lib; git commit -qm nested")
		return f
	}
	for _, test := range []struct {
		name, change string
		dirty        bool
	}{
		{"unchanged", "true", false},
		{"not initialized", "rm -rf inner; mkdir inner", false},
		{"changed file", "echo two > inner/file", true},
		{"hidden change", "cd inner; git update-index --assume-unchanged file; echo two > file", true},
		{"untracked file", "echo extra > inner/extra", true},
		{"new commit", "cd inner; echo two > file; git commit -qam two", true},
		{"unreadable metadata", "rm -rf inner/.git; echo 'gitdir: /nonexistent' > inner/.git", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := nested(t)
			marker := filepath.Join(f.root, "ran")
			f.sh(f.checkout.Dir+"/lib/inner", `git config filter.planted.clean "touch '`+marker+`'; cat"
git config core.fsmonitor "touch '`+marker+`'"`)
			f.sh(f.checkout.Dir+"/lib", test.change+"; rm -f '"+marker+"'")
			if err := f.checkout.VerifyClean(t.Context()); (err != nil) != test.dirty {
				t.Errorf("VerifyClean = %v, want an error: %v", err, test.dirty)
			}
			if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Error("a program configured by the nested submodule ran")
			}
		})
	}
}

// A submodule whose commit cannot be read must not be recorded as unchanged.
func TestUnreadableSubmoduleIsNotCaptured(t *testing.T) {
	f := newSubmoduleFixture(t)
	f.populate()
	f.sh(f.checkout.Dir+"/lib", "echo two > file; git commit -qam two; echo 'ref: refs/heads/missing' > .git/HEAD")
	if s, err := f.checkout.Capture(t.Context(), "snapshot"); err == nil {
		t.Fatalf("captured %+v", s)
	}
}
