package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShimLinksTheExecutableInAPrivateDirectory(t *testing.T) {
	data := shortDir(t)
	exe := filepath.Join(data, "build", "agentic-engineering")
	if err := os.MkdirAll(filepath.Dir(exe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := installShim(data, exe)
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(data, "bin") || binDir(data, exe) != dir {
		t.Fatalf("dir = %s", dir)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("bin dir = %v, %v", info.Mode(), err)
	}
	resolved, _ := filepath.EvalSymlinks(exe)
	if target, err := os.Readlink(filepath.Join(dir, BinaryName)); err != nil || target != resolved {
		t.Fatalf("link = %q, %v", target, err)
	}
	if _, err := installShim(data, exe); err != nil {
		t.Fatalf("second install = %v", err)
	}
	moved := filepath.Join(data, "build", "moved")
	if err := os.Rename(exe, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := installShim(data, moved); err != nil {
		t.Fatal(err)
	}
	resolvedMoved, _ := filepath.EvalSymlinks(moved)
	if target, _ := os.Readlink(filepath.Join(dir, BinaryName)); target != resolvedMoved {
		t.Fatalf("a stale link was kept: %q", target)
	}
}

func TestABundleShipsItsOwnLink(t *testing.T) {
	root := shortDir(t)
	contents := filepath.Join(root, "Antra.app", "Contents")
	exe := filepath.Join(contents, "MacOS", "Antra")
	bin := filepath.Join(contents, "Resources", "bin")
	for _, dir := range []string{filepath.Dir(exe), bin} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(root, "data")
	if got := binDir(data, exe); got != filepath.Join(data, "bin") {
		t.Fatalf("a bundle without the link = %s", got)
	}
	if err := os.Symlink("../../MacOS/Antra", filepath.Join(bin, BinaryName)); err != nil {
		t.Fatal(err)
	}
	resolvedBin, _ := filepath.EvalSymlinks(bin)
	if got := binDir(data, exe); got != resolvedBin && got != bin {
		t.Fatalf("bundle bin = %s", got)
	}
	dir, err := installShim(data, exe)
	if err != nil || (dir != bin && dir != resolvedBin) {
		t.Fatalf("install in a bundle = %s, %v", dir, err)
	}
	if _, err := os.Stat(filepath.Join(data, "bin")); !os.IsNotExist(err) {
		t.Fatalf("a bundle wrote a data-dir link: %v", err)
	}
	if BinDir(data) == "" {
		t.Fatal("BinDir is empty")
	}
}
