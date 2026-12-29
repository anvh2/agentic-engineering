package qa_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func goOrSkip(t *testing.T) string {
	t.Helper()
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not installed")
	}
	return gobin
}

// siblingModules makes two sibling repositories: app requires lib through
// `replace example.com/lib => ../lib`.
func siblingModules(t *testing.T) (lib, app string) {
	t.Helper()
	root := t.TempDir()
	lib, app = filepath.Join(root, "lib"), filepath.Join(root, "app")
	execfixture.InitRepository(t, lib, map[string]string{
		"go.mod": "module example.com/lib\n\ngo 1.22\n",
		"lib.go": "package lib\n\nfunc Name() string { return \"canonical\" }\n",
	})
	execfixture.InitRepository(t, app, map[string]string{
		"go.mod":  "module example.com/app\n\ngo 1.22\n\nrequire example.com/lib v0.0.0\n\nreplace example.com/lib => ../lib\n",
		"main.go": "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/lib\"\n)\n\nfunc main() { fmt.Print(lib.Name()) }\n",
	})
	return lib, app
}

// goRun runs the app module the way an agent turn would: with the issue's
// go.work through GOWORK when there is one.
func goRun(t *testing.T, gobin, dir string, work []byte) (string, error) {
	t.Helper()
	gowork := "off"
	if work != nil {
		gowork = filepath.Join(t.TempDir(), "go.work")
		if err := os.WriteFile(gowork, work, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(gobin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=", "GOWORK="+gowork)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Regression for QA-009 (fixed in a6ff715 for issues that span both
// repositories): with the issue's go.work, app in its worktree builds
// against lib's issue worktree, including the issue's change to lib.
func TestQA009SiblingReferenceUsesTheIssueWorktreeOfTheOtherRepository(t *testing.T) {
	gobin := goOrSkip(t)
	ctx := context.Background()
	lib, app := siblingModules(t)
	if out, err := goRun(t, gobin, app, nil); err != nil || out != "canonical" {
		t.Fatalf("the canonical checkouts must build: %q, %v", out, err)
	}
	libCheckout, err := workspace.Create(ctx, workspace.Repository{ID: 1, Name: "lib", Path: lib}, "ae-qa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workspace.Discard(context.Background(), libCheckout) })
	appCheckout, err := workspace.Create(ctx, workspace.Repository{ID: 2, Name: "app", Path: app}, "ae-qa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workspace.Discard(context.Background(), appCheckout) })
	writeTree(t, libCheckout.Dir, map[string]string{"lib.go": "package lib\n\nfunc Name() string { return \"issue\" }\n"})

	work := workspace.GoWork([]string{libCheckout.Dir, appCheckout.Dir})
	if work == nil {
		t.Fatal("no go.work for an issue that spans two Go modules")
	}
	out, err := goRun(t, gobin, appCheckout.Dir, work)
	if err != nil || strings.TrimSpace(out) != "issue" {
		t.Fatalf("app in its worktree printed %q (%v); it must build against lib's issue worktree", out, err)
	}
}
