package issues

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models/working"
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
			want:  []string{"app/frontend/package.json has no installed node_modules; run npm ci there before frontend checks (needs the npm cache or network access)"},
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

func TestProjectToolsRequireGitAndOnlyWarnAboutTheRest(t *testing.T) {
	empty := t.TempDir() // nothing is on this PATH
	notes, err := checkProjectTools(map[string]working.ProjectTool{
		"docker": {Enabled: true}, "kubectl": {Enabled: true}, "gh": {Enabled: false}, "jira": {Enabled: true},
	}, empty)
	if err != nil {
		t.Fatalf("optional tools must not block: %v", err)
	}
	want := []string{
		"Optional project tool docker was not found on the agent PATH; work that needs it will be blocked",
		"Integration jira: availability is controlled by the native harness; not verified by host preflight",
		"Optional project tool kubectl was not found on the agent PATH; work that needs it will be blocked",
	}
	if !slices.Equal(notes, want) {
		t.Fatalf("notes = %q, want %q", notes, want)
	}
	_, err = checkProjectTools(map[string]working.ProjectTool{"git": {Enabled: true}}, empty)
	failure := preflightFailure(err)
	if failure == nil || failure.Code != codeToolMissing || failure.Key != "executable.git" || failure.Remediation == "" {
		t.Fatalf("a missing required tool must be an actionable failure: %v", err)
	}
	if !errors.Is(err, errors.Unwrap(failure)) {
		t.Fatal("the failure must map to its catalog code")
	}
}
