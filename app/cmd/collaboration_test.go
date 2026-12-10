package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheDataDirectoryIsPrivate(t *testing.T) {
	for name, before := range map[string]os.FileMode{"new": 0, "private": 0o700, "open to everyone": 0o777, "readable by the group": 0o750} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "data")
			if before != 0 {
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(path, before); err != nil {
					t.Fatal(err)
				}
			}
			if err := privateDirectory(path); err != nil {
				t.Fatal(err)
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o700 {
				t.Fatalf("mode = %v, %v", info.Mode(), err)
			}
		})
	}
}
