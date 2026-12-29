package repository

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTreeDoesNotFollowLinks(t *testing.T) {
	outside := t.TempDir()
	write(t, outside, "secret.txt", "outside")
	root := t.TempDir()
	write(t, root, "real/file.txt", "inside")
	links := map[string]string{
		"file-out": filepath.Join(outside, "secret.txt"),
		"dir-out":  outside,
		"file-in":  "real/file.txt",
		"dir-in":   "real",
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	reader, err := openTree(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	for _, path := range []string{"file-out", "dir-out/secret.txt", "file-in", "dir-in/file.txt", "../secret.txt", "real", "missing"} {
		if _, ok := reader.stat(path); ok {
			t.Errorf("stat(%q) followed a link or left the tree", path)
		}
	}
	info, ok := reader.stat("real/file.txt")
	if !ok {
		t.Fatal("a regular file is not seen")
	}
	if content, ok := reader.read("real/file.txt", info, 3); !ok || string(content) != "ins" {
		t.Fatalf("read = %q, %t; want the first 3 bytes", content, ok)
	}
}

func TestTreeRefusesALinkSwappedInAfterTheCheck(t *testing.T) {
	outside := t.TempDir()
	write(t, outside, "secret.txt", "outside")
	for name, target := range map[string]string{"a link out": filepath.Join(outside, "secret.txt"), "a link inside": "other.txt"} {
		root := t.TempDir()
		write(t, root, "go.mod", "module a")
		write(t, root, "other.txt", "module b")
		reader, err := openTree(root)
		if err != nil {
			t.Fatal(err)
		}
		info, ok := reader.stat("go.mod")
		if !ok {
			t.Fatal("go.mod is not seen")
		}
		if err := os.Remove(filepath.Join(root, "go.mod")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(root, "go.mod")); err != nil {
			t.Fatal(err)
		}
		if content, ok := reader.read("go.mod", info, 100); ok {
			t.Errorf("%s: read = %q after the swap", name, content)
		}
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
