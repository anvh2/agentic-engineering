package environment

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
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
		{
			name:  "missing toolchain",
			files: []string{"go.mod", "app/go.mod"},
			want:  []string{"go was not found on the agent PATH"},
		},
		{
			name:  "missing linter",
			files: []string{".golangci.yml"},
			want:  []string{"golangci-lint was not found on the agent PATH"},
		},
		{
			name:  "missing linter of a nested package",
			files: []string{"web/package.json", "web/node_modules/.keep", "web/.golangci.yaml"},
			want:  []string{"golangci-lint was not found on the agent PATH"},
		},
		{name: "installed dependencies", files: []string{"package.json", "node_modules/.keep"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, file := range tc.files {
				write(t, filepath.Join(dir, file))
			}
			if got := Warnings(dir, tools); !slices.Equal(got, tc.want) {
				t.Fatalf("warnings = %q, want %q", got, tc.want)
			}
		})
	}
}

// The advice names a command that can succeed. A package without dependencies
// needs none: in the benchmark gate, npm ci in a package without a lockfile and
// without dependencies cost three turns (finding F1).
func TestInstallAdviceFollowsWhatThePackageDeclares(t *testing.T) {
	const (
		needs = `{"devDependencies":{"typescript":"5.7.3"}}`
		none  = `{"name":"web","scripts":{"test":"node --test"}}`
		noNpm = " has no installed node_modules; no npm lockfile exists, so npm ci cannot work: install with the package manager the repository names, or with npm install --no-package-lock, and add no lockfile"
		ci    = " has no installed node_modules; run npm ci in %s before its checks (needs the npm cache or network access)"
	)
	tools := fakeTools(t, map[string]string{"npm": "exit 0"})
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{
			name:  "gate fixture: no lockfile and no dependencies",
			files: map[string]string{"web/package.json": none},
		},
		{
			name:  "a lockfile without dependencies",
			files: map[string]string{"package.json": none, "package-lock.json": "{}"},
		},
		{
			name:  "lockfile",
			files: map[string]string{"package.json": needs, "package-lock.json": "{}"},
			want:  []string{"package.json" + fmt.Sprintf(ci, ".")},
		},
		{
			name:  "nested frontend",
			files: map[string]string{"app/frontend/package.json": needs, "app/frontend/npm-shrinkwrap.json": "{}"},
			want:  []string{"app/frontend/package.json" + fmt.Sprintf(ci, "app/frontend")},
		},
		{
			name:  "workspace with the lockfile at its root",
			files: map[string]string{"package.json": none, "package-lock.json": "{}", "packages/ui/package.json": needs},
			want:  []string{"packages/ui/package.json" + fmt.Sprintf(ci, ".")},
		},
		{
			name:  "no lockfile",
			files: map[string]string{"web/package.json": needs},
			want:  []string{"web/package.json" + noNpm},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, tc.files)
			if got := Warnings(dir, tools); !slices.Equal(got, tc.want) {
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
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"devDependencies":{"typescript":"5.7.3"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	checkouts := []workspace.Checkout{{Dir: dir}}
	const description = "golangci-lint reports nothing"
	prompt := Prompt(tools, checkouts, "", description)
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
	if prompt := Prompt(tools, checkouts, "", description); prompt != "" {
		t.Errorf("prompt after the installation = %q", prompt)
	}
	if prompt := Prompt("", checkouts, "", description); prompt != "" {
		t.Errorf("prompt without a checked environment = %q", prompt)
	}
}

func TestProjectToolsRequireGitAndOnlyWarnAboutTheRest(t *testing.T) {
	empty := t.TempDir() // nothing is on this PATH
	notes, err := CheckProjectTools(map[string]projectmodel.ProjectTool{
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
	_, err = CheckProjectTools(map[string]projectmodel.ProjectTool{"git": {Enabled: true}}, empty)
	failure := runtimeapi.AsPreflightError(err)
	if failure == nil || failure.Code != runtimeapi.CodeToolMissing || failure.Key != "executable.git" || failure.Remediation == "" {
		t.Fatalf("a missing required tool must be an actionable failure: %v", err)
	}
	if !errors.Is(err, errors.Unwrap(failure)) {
		t.Fatal("the failure must map to its catalog code")
	}
}
