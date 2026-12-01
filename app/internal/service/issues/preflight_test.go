package issues

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestEnvironmentWarnings(t *testing.T) {
	write := func(t *testing.T, path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tools := t.TempDir()
	write(t, filepath.Join(tools, "npm"))
	cases := []struct {
		name  string
		files []string
		want  []string
	}{
		{name: "no markers"},
		{name: "missing toolchain", files: []string{"go.mod", "app/go.mod"}, want: []string{"go was not found on the agent PATH"}},
		{name: "installed dependencies", files: []string{"package.json", "node_modules/.keep"}},
		{
			name:  "dependencies not installed",
			files: []string{"app/frontend/package.json"},
			want:  []string{"app/frontend/package.json has no installed node_modules; frontend checks may be blocked without network access"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, file := range tc.files {
				write(t, filepath.Join(dir, file))
			}
			if got := environmentWarnings(dir, tools); !slices.Equal(got, tc.want) {
				t.Fatalf("warnings = %q, want %q", got, tc.want)
			}
		})
	}
}
