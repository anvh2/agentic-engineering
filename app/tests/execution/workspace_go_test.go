package execution_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// R4.7: an issue across two Go repositories gives each turn a go.work that
// joins both worktrees, so one repository builds against the other's changes.
func TestTurnsJoinTheIssuesGoWorktreesInOneWorkspace(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	for i, module := range []string{"example.com/api", "example.com/lib"} {
		if err := os.WriteFile(filepath.Join(f.Repos[i], "go.mod"), []byte("module "+module+"\n\ngo 1.22\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		execfixture.Git(t, f.Repos[i], "add", "go.mod")
		execfixture.Git(t, f.Repos[i], "-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", "go module")
	}
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	specs := append(f.AssigneeAdapter().Specs(), f.ReviewerAdapter().Specs()...)
	if len(specs) < 2 || len(view.Repositories) != 2 {
		t.Fatalf("turns = %d, repositories = %d", len(specs), len(view.Repositories))
	}
	for _, spec := range specs {
		if spec.GoWork == "" || !strings.HasPrefix(spec.GoWork, spec.CacheDirectory+string(filepath.Separator)) {
			t.Fatalf("turn GoWork = %q (cache %q); want a go.work in the turn's cache directory", spec.GoWork, spec.CacheDirectory)
		}
		if !strings.Contains(spec.Prompt, "GOWORK") {
			t.Fatal("the turn prompt does not mention the Go workspace")
		}
		raw, err := os.ReadFile(spec.GoWork)
		if err != nil {
			t.Fatal(err)
		}
		for _, repository := range view.Repositories {
			if !strings.Contains(string(raw), `"`+repository.Checkout.Dir+`"`) {
				t.Fatalf("go.work does not use worktree %s:\n%s", repository.Checkout.Dir, raw)
			}
		}
		for _, repo := range f.Repos {
			if strings.Contains(string(raw), `"`+repo+`"`) {
				t.Fatalf("go.work uses the canonical checkout %s:\n%s", repo, raw)
			}
		}
	}
}
