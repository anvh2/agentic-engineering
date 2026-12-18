package execution_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// cloneSupported reports whether dir's file system takes the copy-on-write
// clone that dependency seeding uses.
func cloneSupported(t *testing.T, dir string) bool {
	t.Helper()
	src := filepath.Join(dir, "probe-src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	// An empty folder copies without cloning anything, so probe with a file.
	if err := os.WriteFile(filepath.Join(src, "file"), []byte("probe"), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(src)
	dst := filepath.Join(dir, "probe-dst")
	defer os.RemoveAll(dst)
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("cp", "-cR", src, dst).Run() == nil
	case "linux":
		return exec.Command("cp", "-R", "--reflink=always", src, dst).Run() == nil
	}
	return false
}

// R4.4: a fresh isolated worktree starts with the node_modules the Owner's
// checkout installed for the same npm lockfile, without network access, and
// a write in the worktree's tree does not reach the checkout.
func TestIsolatedWorktreeSeedsTheCheckoutsInstalledDependencies(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	repo := f.Repos[0]
	for name, content := range map[string]string{
		".gitignore":        "node_modules/\n",
		"package.json":      `{"name":"web","private":true,"dependencies":{"left":"1.0.0"}}` + "\n",
		"package-lock.json": `{"name":"web","lockfileVersion":3,"packages":{}}` + "\n",
	} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	execfixture.Git(t, repo, "add", ".gitignore", "package.json", "package-lock.json")
	execfixture.Git(t, repo, "-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", "npm project")
	installed := filepath.Join(repo, "node_modules", "left", "index.js")
	if err := os.MkdirAll(filepath.Dir(installed), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installed, []byte("module.exports = 'checkout'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	canClone := cloneSupported(t, repo)
	if !canClone && runtime.GOOS == "darwin" {
		t.Fatal("APFS clone is unavailable in the test repository")
	}

	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	seeded := filepath.Join(view.Repositories[0].Checkout.Dir, "node_modules", "left", "index.js")
	if !canClone {
		if _, err := os.Lstat(filepath.Dir(filepath.Dir(seeded))); !os.IsNotExist(err) {
			t.Fatalf("without clone support the worktree must keep no node_modules: %v", err)
		}
		t.Skip("this file system cannot clone; seeding is checked where it can (macOS CI)")
	}
	if got, err := os.ReadFile(seeded); err != nil || string(got) != "module.exports = 'checkout'\n" {
		t.Fatalf("worktree node_modules = %q, %v; want the checkout's installed tree", got, err)
	}
	if err := os.WriteFile(seeded, []byte("changed in the worktree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(installed); err != nil || string(got) != "module.exports = 'checkout'\n" {
		t.Fatalf("checkout node_modules = %q, %v; a worktree write reached it", got, err)
	}
}
