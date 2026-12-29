package qa_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// QA-009: cross-repository builds break in isolated worktrees. Sibling
// repositories that refer to each other by relative path (a Go replace
// directive, go.work, npm file: dependencies) build in the canonical
// checkouts, but each issue worktree lives under its own repository's
// .worktrees/ directory, so ../lib no longer points at the issue's lib
// worktree (or at anything).
func TestQA009SiblingRepositoryReferencesResolveInsideTheIssue(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not installed")
	}
	ctx := context.Background()
	root := t.TempDir()
	lib, app := filepath.Join(root, "lib"), filepath.Join(root, "app")
	execfixture.InitRepository(t, lib, map[string]string{
		"go.mod": "module example.com/lib\n\ngo 1.22\n",
		"lib.go": "package lib\n\nfunc Name() string { return \"lib\" }\n",
	})
	execfixture.InitRepository(t, app, map[string]string{
		"go.mod":  "module example.com/app\n\ngo 1.22\n\nrequire example.com/lib v0.0.0\n\nreplace example.com/lib => ../lib\n",
		"main.go": "package main\n\nimport \"example.com/lib\"\n\nfunc main() { println(lib.Name()) }\n",
	})
	build := func(dir string) error {
		cmd := exec.Command(gobin, "build", "./...")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=-mod=mod", "GOWORK=off")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Logf("go build in %s: %v\n%s", dir, err, out)
		}
		return err
	}
	if err := build(app); err != nil {
		t.Fatalf("the canonical checkouts must build: %v", err)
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
	// The workflow links an issue's worktrees once it has created them all.
	if err := workspace.LinkSiblings([]workspace.Checkout{libCheckout, appCheckout}); err != nil {
		t.Fatal(err)
	}

	if err := build(appCheckout.Dir); err != nil {
		t.Fatalf("app does not build in its issue worktree %s: ../lib resolves to %s, not to the issue's lib worktree %s",
			appCheckout.Dir, filepath.Join(filepath.Dir(appCheckout.Dir), "lib"), libCheckout.Dir)
	}
}
