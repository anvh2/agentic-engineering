package qa_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// toolDir writes executable shell scripts and returns their directory.
func toolDir(t *testing.T, scripts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// writeTree writes files below root.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// isolatedPATH is a PATH with the given tool directory first and only the
// system directories after it, so a real Node, npm or Go on the host is
// not visible. It keeps git and sh.
func isolatedPATH(tools string) string {
	return strings.Join([]string{tools, "/usr/bin", "/bin"}, string(os.PathListSeparator))
}

// loginShell makes the harness PATH probe return the current PATH.
func loginShell(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shell")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf %s \"$PATH\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", path)
}
