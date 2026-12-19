package workspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// goRepos lays out two repositories the way an issue's worktrees sit: api
// depends on lib through a relative replace that only holds in the canonical
// checkouts, so inside a worktree the build fails without a workspace.
func goRepos(t *testing.T) (api, lib string) {
	t.Helper()
	// The temporary directory is resolved because go.work names resolved
	// directories; on macOS t.TempDir() is under the /var symlink.
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	api = filepath.Join(base, "api", ".worktrees", "ae-fix-1")
	lib = filepath.Join(base, "lib", ".worktrees", "ae-fix-1")
	writeFiles(t, api, map[string]string{
		"go.mod":  "module example.com/api\n\ngo 1.22\n\nrequire example.com/lib v0.0.0\n\nreplace example.com/lib => ../lib\n",
		"main.go": "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/lib\"\n)\n\nfunc main() { fmt.Print(lib.Name()) }\n",
	})
	writeFiles(t, lib, map[string]string{
		"go.mod":       "module example.com/lib\n\ngo 1.23\n",
		"lib.go":       "package lib\n\nfunc Name() string { return \"from the lib worktree\" }\n",
		"tools/go.mod": "module example.com/lib/tools\n\ngo 1.21\n",
	})
	return api, lib
}

func goRun(t *testing.T, dir string, env ...string) (string, error) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on PATH")
	}
	cmd := exec.Command("go", "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), append([]string{"GOPROXY=off", "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local", "GOWORK=off"}, env...)...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestGoWorkBuildsOneWorktreeAgainstAnother(t *testing.T) {
	api, lib := goRepos(t)
	if out, err := goRun(t, api); err == nil || !strings.Contains(out, "replacement directory ../lib does not exist") {
		t.Fatalf("without a workspace the worktree build = %q, %v; want the broken relative replace", out, err)
	}
	content := GoWork([]string{api, lib})
	if content == nil {
		t.Fatal("no go.work for two worktrees with Go modules")
	}
	text := string(content)
	for _, want := range []string{"go 1.23\n", `"` + api + `"`, `"` + lib + `"`, `"` + filepath.Join(lib, "tools") + `"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("go.work lacks %s:\n%s", want, text)
		}
	}
	work := filepath.Join(t.TempDir(), "go.work")
	if err := os.WriteFile(work, content, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := goRun(t, api, "GOWORK="+work, "GOFLAGS=")
	if err != nil || out != "from the lib worktree" {
		t.Fatalf("with the workspace the build = %q, %v; want lib's worktree", out, err)
	}
}

func TestGoWorkIsNilWhenThereIsNothingToJoin(t *testing.T) {
	api, lib := goRepos(t)
	docs := t.TempDir()
	writeFiles(t, docs, map[string]string{"README.md": "docs"})
	if GoWork([]string{api}) != nil || GoWork([]string{api, docs}) != nil {
		t.Fatal("one Go repository needs no workspace")
	}
	dup := t.TempDir()
	writeFiles(t, dup, map[string]string{"go.mod": "module example.com/lib\n\ngo 1.22\n"})
	if GoWork([]string{api, lib, dup}) != nil {
		t.Fatal("two modules with one path cannot share a workspace")
	}
	writeFiles(t, lib, map[string]string{"go.work": "go 1.23\n\nuse .\n"})
	if GoWork([]string{api, lib}) != nil {
		t.Fatal("a repository's own go.work must be left in charge")
	}
}

// QA-019: Go ignores vendor/ in workspace mode and refuses -mod=mod there,
// so joining a vendored module, or any module under GOFLAGS=-mod=..., would
// break a build that worked offline.
func TestGoWorkLeavesVendoredModulesAndModFlagsAlone(t *testing.T) {
	api, lib := goRepos(t)
	if GoWork([]string{api, lib}) == nil {
		t.Fatal("two plain modules should be joined")
	}
	t.Setenv("GOFLAGS", "-mod=vendor")
	if GoWork([]string{api, lib}) != nil {
		t.Fatal("GOFLAGS sets -mod, which workspace mode refuses or ignores")
	}
	t.Setenv("GOFLAGS", "")
	writeFiles(t, api, map[string]string{"vendor/modules.txt": "# example.com/lib v0.0.0 => ../lib\n"})
	if GoWork([]string{api, lib}) != nil {
		t.Fatal("a module that vendors its dependencies must keep building from vendor/")
	}
}

// A repository reached through a symlink must still get a go.work that names
// the directory a process started there sees.
func TestGoWorkNamesResolvedDirectoriesForSymlinkedWorktrees(t *testing.T) {
	api, lib := goRepos(t)
	links := t.TempDir()
	apiLink, libLink := filepath.Join(links, "api"), filepath.Join(links, "lib")
	for link, target := range map[string]string{apiLink: api, libLink: lib} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	text := string(GoWork([]string{apiLink, libLink}))
	for _, want := range []string{`"` + api + `"`, `"` + lib + `"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("go.work lacks the resolved %s:\n%s", want, text)
		}
	}
	if strings.Contains(text, links) {
		t.Fatalf("go.work names a symlink:\n%s", text)
	}
	if GoWork([]string{filepath.Join(links, "missing"), libLink}) != nil {
		t.Fatal("a directory that cannot be resolved leaves nothing to join")
	}
}
