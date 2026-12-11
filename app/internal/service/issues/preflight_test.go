package issues

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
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
		{name: "missing linter", files: []string{".golangci.yml"}, want: []string{"golangci-lint was not found on the agent PATH"}},
		{name: "missing linter of a nested package", files: []string{"web/package.json", "web/node_modules/.keep", "web/.golangci.yaml"}, want: []string{"golangci-lint was not found on the agent PATH"}},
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

// An agent is told what is missing now, not what was missing when the run
// began: an earlier turn may have installed it.
func TestEnvironmentPromptFollowsTheWorktree(t *testing.T) {
	tools, dir := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(tools, "npm"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, checkouts := &participant{searchPath: tools}, []workspace.Checkout{{Dir: dir}}
	request := StartRequest{Description: "golangci-lint reports nothing"}
	prompt := environmentPrompt(p, checkouts, request)
	for _, want := range []string{"package.json has no installed node_modules", "golangci-lint was not found"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q: %s", want, prompt)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "node_modules"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tools, "golangci-lint"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if prompt := environmentPrompt(p, checkouts, request); prompt != "" {
		t.Errorf("prompt after the installation = %q", prompt)
	}
	if prompt := environmentPrompt(&participant{}, checkouts, request); prompt != "" {
		t.Errorf("prompt without a checked environment = %q", prompt)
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
