//go:build qarepro

package qa_test

import (
	"context"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
)

// QA-009 (narrowed at 701cd09): an issue scoped to app alone, where app's
// go.mod says `replace example.com/lib => ../lib`. Only app gets a worktree,
// so the issue's go.work (workspace.GoWork) is nil, and ../lib from
// <app>/.worktrees/<issue> points at nothing: the agent cannot build or test.
// Expected: the build uses the canonical lib checkout (or the issue tells
// the Director to add lib to its scope before it starts).
func TestQA009SiblingReferenceBuildsWhenOnlyOneRepositoryIsInScope(t *testing.T) {
	gobin := goOrSkip(t)
	ctx := context.Background()
	lib, app := siblingModules(t)
	_ = lib
	appCheckout, err := workspace.Create(ctx, workspace.Repository{ID: 2, Name: "app", Path: app}, "ae-qa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workspace.Discard(context.Background(), appCheckout) })
	work := workspace.GoWork([]string{appCheckout.Dir})
	if out, err := goRun(t, gobin, appCheckout.Dir, work); err != nil {
		t.Fatalf("app does not build in its issue worktree with the issue's go.work (%d bytes): %v\n%s", len(work), err, out)
	}
}
