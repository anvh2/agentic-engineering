//go:build qarepro

package qa_test

import (
	"context"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// QA-019 (regression from the QA-009 fix in a6ff715): when an issue spans
// two Go repositories, every turn runs with GOWORK set to a go.work that
// joins them. In workspace mode Go ignores each module's vendor directory,
// so a vendored repository that built offline in its worktree now needs the
// module cache or the network, which the sandbox does not give: the build
// fails with "module lookup disabled". (A GOFLAGS=-mod=mod in the Owner's
// environment fails the same way: "-mod may only be set to readonly or
// vendor when in workspace mode".) Expected: no go.work when a joined
// module vendors its dependencies, or a go.work that keeps them working.
func TestQA019IssueGoWorkKeepsVendoredModulesBuilding(t *testing.T) {
	gobin := goOrSkip(t)
	t.Setenv("GOMODCACHE", t.TempDir()) // nothing cached: the vendor directory is the only source
	ctx := context.Background()
	lib, app := siblingModules(t)
	// app also depends on example.com/dep, vendored, as many company repositories do.
	writeTree(t, app, map[string]string{
		"go.mod":                        "module example.com/app\n\ngo 1.22\n\nrequire (\n\texample.com/dep v1.0.0\n\texample.com/lib v0.0.0\n)\n\nreplace example.com/lib => ../lib\n",
		"main.go":                       "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/dep\"\n\t\"example.com/lib\"\n)\n\nfunc main() { fmt.Print(dep.V(), lib.Name()) }\n",
		"vendor/example.com/dep/dep.go": "package dep\n\nfunc V() string { return \"dep-\" }\n",
		"vendor/example.com/lib/lib.go": "package lib\n\nfunc Name() string { return \"canonical\" }\n",
		"vendor/modules.txt":            "# example.com/dep v1.0.0\n## explicit; go 1.22\nexample.com/dep\n# example.com/lib v0.0.0 => ../lib\n## explicit; go 1.22\nexample.com/lib\n# example.com/lib => ../lib\n",
	})
	execfixture.Git(t, app, "add", ".")
	execfixture.Git(t, app, "-c", "user.name=Dev", "-c", "user.email=dev@localhost", "commit", "-q", "-m", "vendor dep")
	if out, err := goRun(t, gobin, app, nil); err != nil {
		t.Fatalf("the canonical vendored checkout must build offline: %v\n%s", err, out)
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

	work := workspace.GoWork([]string{libCheckout.Dir, appCheckout.Dir})
	if out, err := goRun(t, gobin, appCheckout.Dir, work); err != nil {
		t.Fatalf("app no longer builds in its issue worktree once the issue's go.work is set (%d bytes): %v\n%s", len(work), err, out)
	}
}
