package workspace

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// seedDepth and seedScan bound the walk for package manifests, like the
// preflight manifest scan.
const (
	seedDepth   = 3
	seedScan    = 4000
	seedTimeout = 2 * time.Minute
)

var npmLockfiles = []string{"package-lock.json", "npm-shrinkwrap.json"}

// cloneTree makes dst a copy-on-write clone of the directory src, so writes in
// the worktree never reach the Owner's checkout. It fails where the file
// system cannot clone, and the caller then leaves dst absent.
var cloneTree = func(ctx context.Context, src, dst string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "cp", "-cR", src, dst)
	case "linux":
		cmd = exec.CommandContext(ctx, "cp", "-R", "--reflink=always", src, dst)
	default:
		return fs.ErrInvalid
	}
	return cmd.Run()
}

// SeedDependencies gives a fresh worktree the node_modules its canonical
// checkout already installed, where both pin the same npm lockfile. It needs
// no network and no credentials, copies only by copy-on-write clone, and never
// fails the worktree: it returns the folders (relative to the worktree, "."
// for the root) it seeded and leaves the rest for preflight to report.
func SeedDependencies(ctx context.Context, canonical, worktree string) []string {
	ctx, cancel := context.WithTimeout(ctx, seedTimeout)
	defer cancel()
	var seeded []string
	visited := 0
	_ = filepath.WalkDir(worktree, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(worktree, path)
		if err != nil {
			return fs.SkipDir
		}
		if relative != "." {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || strings.Count(relative, string(filepath.Separator)) >= seedDepth {
				return fs.SkipDir
			}
		}
		if visited++; visited > seedScan || ctx.Err() != nil {
			return fs.SkipAll
		}
		if seedable(canonical, worktree, relative) {
			target := filepath.Join(path, "node_modules")
			if cloneTree(ctx, filepath.Join(canonical, relative, "node_modules"), target) == nil {
				seeded = append(seeded, filepath.ToSlash(relative))
			} else {
				_ = os.RemoveAll(target)
			}
		}
		return nil
	})
	return seeded
}

func seedable(canonical, worktree, relative string) bool {
	if _, err := os.Stat(filepath.Join(worktree, relative, "package.json")); err != nil {
		return false
	}
	if _, err := os.Lstat(filepath.Join(worktree, relative, "node_modules")); err == nil {
		return false
	}
	installed, err := os.Lstat(filepath.Join(canonical, relative, "node_modules"))
	if err != nil || !installed.IsDir() {
		return false
	}
	for _, name := range npmLockfiles {
		ours, err := os.ReadFile(filepath.Join(worktree, relative, name))
		if err != nil {
			continue
		}
		theirs, err := os.ReadFile(filepath.Join(canonical, relative, name))
		return err == nil && bytes.Equal(ours, theirs)
	}
	return false
}
