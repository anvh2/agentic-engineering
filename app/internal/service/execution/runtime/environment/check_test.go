package environment

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

func TestEnvironmentPreflightRejectsUnsupportedNodeBeforeInference(t *testing.T) {
	dir, tools := t.TempDir(), t.TempDir()
	for name, body := range map[string]string{"node": "#!/bin/sh\necho v20.0.0\n", "npm": "#!/bin/sh\nexit 0\n"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"test":"node --experimental-strip-types --test"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Check(context.Background(), dir, tools, 10*time.Second); err == nil {
		t.Fatal("unsupported Node accepted")
	}
	if err := os.WriteFile(filepath.Join(tools, "node"), []byte("#!/bin/sh\necho v22.14.0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := Check(context.Background(), dir, tools, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, ".ae-preflight-*"))
	if err != nil || len(files) != 0 {
		t.Fatalf("probe leaked: %v %v", files, err)
	}
}

func TestManifestsAreReadOnlyFromRegularFilesOfTheWorktree(t *testing.T) {
	tools := t.TempDir()
	for name, body := range map[string]string{"go": "echo go version go1.26.0 darwin/arm64", "node": "echo v22.14.0", "npm": "exit 0"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "private")
	if err := os.WriteFile(outside, []byte("99"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []struct {
		name  string
		ok    bool
		place func(dir, path string) error
	}{
		{"pipe", false, func(_, path string) error { return syscall.Mkfifo(path, 0o600) }},
		{"directory", false, func(_, path string) error { return os.Mkdir(path, 0o700) }},
		{"link out of the worktree", false, func(_, path string) error { return os.Symlink(outside, path) }},
		{"oversized", false, func(_, path string) error {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				return err
			}
			return os.Truncate(path, maxManifestBytes+1)
		}},
		{"link inside the worktree", true, func(dir, path string) error {
			if err := os.WriteFile(filepath.Join(dir, "shared"), []byte("{}"), 0o600); err != nil {
				return err
			}
			return os.Symlink("shared", path)
		}},
	} {
		for _, manifest := range []string{"go.mod", "package.json", ".nvmrc"} {
			if kind.ok && manifest == ".nvmrc" {
				continue
			}
			t.Run(kind.name+"/"+manifest, func(t *testing.T) {
				dir := t.TempDir()
				if manifest == ".nvmrc" {
					if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if err := kind.place(dir, filepath.Join(dir, manifest)); err != nil {
					t.Fatal(err)
				}
				done := make(chan error, 1)
				go func() { done <- Check(context.Background(), dir, tools, 10*time.Second) }()
				select {
				case err := <-done:
					if kind.ok {
						if err != nil {
							t.Fatal(err)
						}
						return
					}
					if failure := exemodels.AsPreflightError(err); failure == nil || failure.Code != exemodels.CodeManifestUnreadable {
						t.Fatalf("environmentCheck = %v, want an unreadable manifest", err)
					}
				case <-time.After(20 * time.Second):
					t.Fatal("reading the manifest blocked")
				}
			})
		}
	}
}

func TestNodeRequirements(t *testing.T) {
	for _, tc := range []struct {
		version, requirement string
		ok                   bool
	}{
		{"v22.14.0", ">=22", true}, {"v20.1.0", ">=22", false}, {"v22.14.0", "^22.0.0", true},
		{"v22.14.0", ">=20 <23", true}, {"v24.1.0", ">=20 <23", false}, {"v22.14.0", "20 || 22", true},
		{"v22.14.0", "banana", false}, {"v22.14.0", "~22.13.0", false},
		// npm's forms: spaces after operators, hyphen ranges, wildcards.
		{"v22.14.0", ">= 18", true}, {"v22.14.0", "18 - 24", true}, {"v25.0.0", "18 - 24", false},
		{"v22.14.0", "*", true}, {"v22.14.0", ">=18.x", true}, {"v22.14.0", "22.14", true}, {"v22.15.0", "22.14", false},
		// Partial upper bounds and tilde cover the whole line they name.
		{"v24.5.0", "<=24", true}, {"v25.0.0", "<=24", false}, {"v24.5.0", "<=24.x", true},
		{"v24.5.0", ">=18 <=24", true}, {"v24.5.0", "~24", true}, {"v25.0.0", "~24", false},
		{"v22.14.0", "~22.14", true}, {"v22.15.0", "~22.14", false},
		{"v24.0.0", ">23", true}, {"v23.9.0", ">23", false}, {"v24.0.0", "<24", false},
		{"v22.14.0", "^22", true}, {"v23.0.0", "^22", false},
		// Release names in version files are not versions to judge.
		{"v22.14.0", "lts/*", true}, {"v22.14.0", "lts/jod", true}, {"v22.14.0", "node", true},
	} {
		if got := checkNodeEngine(tc.version, tc.requirement) == nil; got != tc.ok {
			t.Errorf("%s %s: %v", tc.version, tc.requirement, got)
		}
	}
}

func TestDependenciesAreFoundInTheRepositoryAboveAnIsolatedWorktree(t *testing.T) {
	repo := t.TempDir()
	worktree := filepath.Join(repo, ".worktrees", "ae-issue-assignee")
	if err := os.MkdirAll(worktree, 0o700); err != nil {
		t.Fatal(err)
	}
	if dependenciesInstalled(worktree) {
		t.Fatal("no install exists yet; the system temp directory must not count")
	}
	if err := os.MkdirAll(filepath.Join(repo, "node_modules"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !dependenciesInstalled(worktree) {
		t.Fatal("the repository's node_modules is visible to Node from its worktree")
	}
	tools := t.TempDir()
	for name, body := range map[string]string{"node": "#!/bin/sh\necho v22.14.0\n", "npm": "#!/bin/sh\nexit 0\n"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(worktree, "package.json"), []byte(`{"devDependencies":{"typescript":"5.7.3"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Check(context.Background(), worktree, tools, 10*time.Second); err != nil {
		t.Fatalf("a declared dependency installed in the repository must pass preflight: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(repo, "node_modules")); err != nil {
		t.Fatal(err)
	}
	if err := Check(context.Background(), worktree, tools, 10*time.Second); err != nil {
		t.Fatalf("missing dependencies must not fail preflight: %v", err)
	}
	if got := Warnings(worktree, tools); len(got) != 1 || !strings.Contains(got[0], "npm install --no-package-lock") {
		t.Fatalf("missing dependencies must be reported with a remedy: %q", got)
	}
}

func fakeTools(t *testing.T, scripts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

const goSelection = `if [ "$GOTOOLCHAIN" = local ]; then echo "go version go1.25.10 darwin/arm64"; exit 0; fi
if [ -n "$CACHED" ] || [ -f "$HOME/.cached" ]; then echo "go version go1.26.11 darwin/arm64"; exit 0; fi
if [ "$GOPROXY" = off ]; then echo "go: download go1.26.11 for darwin/arm64: toolchain not available" >&2; exit 1; fi
echo "go version go1.26.11 darwin/arm64"`

func TestGoToolchainFollowsTheModuleAndUsesACachedToolchain(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"app/go.mod": "module x\n\ngo 1.26.11\n"})
	tools := fakeTools(t, map[string]string{"go": goSelection})

	err := Check(context.Background(), dir, tools, 5*time.Second)
	failure := exemodels.AsPreflightError(err)
	if failure == nil || failure.Code != exemodels.CodeGoToolchainMissing || failure.Path != "app" {
		t.Fatalf("uncached toolchain = %#v (%v)", failure, err)
	}
	for _, want := range []string{"1.26.11", "1.25.10", "GOTOOLCHAIN=go1.26.11"} {
		if !strings.Contains(failure.Report(), want) {
			t.Errorf("report lacks %q: %s", want, failure.Report())
		}
	}
	if !errors.Is(err, erp.IssuePreflightFailed) {
		t.Fatalf("public error is not the catalog code: %v", err)
	}

	writeFiles(t, home, map[string]string{".cached": ""})
	if err := Check(context.Background(), dir, tools, 5*time.Second); err != nil {
		t.Fatalf("a cached toolchain must satisfy go.mod: %v", err)
	}
}

func TestGoVersionBelowTheModuleIsReportedWhenSelectionIsPinnedLocal(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"go.mod": "module x\n\ngo 1.26.11\n"})
	tools := fakeTools(t, map[string]string{"go": `echo "go version go1.25.10 darwin/arm64"`})
	failure := exemodels.AsPreflightError(Check(context.Background(), dir, tools, 5*time.Second))
	if failure == nil || failure.Code != exemodels.CodeGoVersion || failure.Key != "go.version" {
		t.Fatalf("failure = %#v", failure)
	}
}

func TestMissingRequiredToolIsActionableAndSanitized(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"web/package.json": "{}"})
	tools := fakeTools(t, map[string]string{"node": "echo v22.14.0"})
	err := Check(context.Background(), dir, tools, 5*time.Second)
	failure := exemodels.AsPreflightError(err)
	if failure == nil || failure.Code != exemodels.CodeToolMissing || failure.Key != "executable.npm" || failure.Path != "web" {
		t.Fatalf("failure = %#v (%v)", failure, err)
	}
	if failure.Remediation == "" || strings.Contains(failure.Report(), dir) {
		t.Fatalf("report must carry a remedy and hide the worktree path: %s", failure.Report())
	}
}

func TestNestedManifestsAreDiscoveredWithoutAFixedLayout(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":                            "module root\n",
		"services/billing/go.mod":           "module billing\n",
		"packages/ui/package.json":          "{}",
		"node_modules/dep/package.json":     "{}",
		".worktrees/old/go.mod":             "module old\n",
		"vendor/x/go.mod":                   "module vendored\n",
		"a/b/c/d/deep/go.mod":               "module toodeep\n",
		"web/node_modules/pkg/package.json": "{}",
	})
	got := manifestDirectories(dir)
	want := []string{".", "packages/ui", "services/billing"}
	if !slices.Equal(got, want) {
		t.Fatalf("manifestDirectories = %q, want %q", got, want)
	}
}

func TestOptionalProjectToolDoesNotBlockButARepositoryRequirementDoes(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"go.mod": "module x\n"})
	tools := fakeTools(t, map[string]string{"go": `echo "go version go1.26.11 darwin/arm64"`})
	if err := Check(context.Background(), dir, tools, 5*time.Second); err != nil {
		t.Fatalf("a repository whose tools exist must pass: %v", err)
	}
	if err := os.Remove(filepath.Join(tools, "go")); err != nil {
		t.Fatal(err)
	}
	if failure := exemodels.AsPreflightError(Check(context.Background(), dir, tools, 5*time.Second)); failure == nil || failure.Code != exemodels.CodeToolMissing {
		t.Fatalf("missing go for a Go module = %#v", failure)
	}
}

func TestDiagnosticsAreSanitized(t *testing.T) {
	t.Setenv("HOME", "/Users/someone")
	got := exemodels.Sanitize("failed in /work/tree/app with /Users/someone/.npmrc token=abc123 Bearer xyz\nline two\x00", "/work/tree")
	for _, leaked := range []string{"/work/tree", "/Users/someone", "abc123", "xyz", "\n", "\x00"} {
		if strings.Contains(got, leaked) {
			t.Errorf("%q leaked from %q", leaked, got)
		}
	}
	if long := exemodels.Sanitize(strings.Repeat("x", 5000)); len([]rune(long)) > exemodels.MaxDiagnosticRunes {
		t.Fatalf("diagnostic length %d", len([]rune(long)))
	}
	if got := exemodels.Identifier("my repo/é"); strings.ContainsAny(got, " é") {
		t.Fatalf("identifier = %q", got)
	}
}

func TestNestedSubProjectsOnlyWarnWhenTheRootHasAManifest(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":                     "module root\n",
		"examples/site/package.json": `{"engines":{"node":">=99"}}`,
	})
	tools := fakeTools(t, map[string]string{"go": `echo "go version go1.26.11 darwin/arm64"`})
	if err := Check(context.Background(), dir, tools, 5*time.Second); err != nil {
		t.Fatalf("a nested sub-project must not block the root project: %v", err)
	}
	warnings := Warnings(dir, tools)
	if !slices.ContainsFunc(warnings, func(w string) bool { return strings.Contains(w, "npm") }) {
		t.Fatalf("the nested sub-project's missing npm must still be warned about: %q", warnings)
	}
}
