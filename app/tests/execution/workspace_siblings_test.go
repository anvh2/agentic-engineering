package execution_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// QA-009: a relative path from one repository to a sibling (a Go replace,
// an npm file: dependency) reaches the sibling's issue worktree, with the
// issue's changes, from inside the issue worktree.
func TestASiblingPathReachesTheSiblingsIssueWorktree(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	if filepath.Dir(f.Repos[0]) != filepath.Dir(f.Repos[1]) {
		t.Skip("the fixture's repositories are not siblings")
	}
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if len(view.Repositories) != 2 {
		t.Fatalf("repositories = %d", len(view.Repositories))
	}
	first, second := view.Repositories[0].Checkout.Dir, view.Repositories[1].Checkout.Dir
	sibling := filepath.Join(first, "..", filepath.Base(f.Repos[1]))
	got, err := filepath.EvalSymlinks(sibling)
	if err != nil {
		t.Fatalf("../%s does not resolve inside the issue worktree: %v", filepath.Base(f.Repos[1]), err)
	}
	want, err := filepath.EvalSymlinks(second)
	if err != nil || got != want {
		t.Fatalf("../%s resolves to %s, want the sibling's issue worktree %s (%v)", filepath.Base(f.Repos[1]), got, want, err)
	}
	if _, err := os.Stat(filepath.Join(f.Repos[0], ".worktrees")); err != nil {
		t.Fatal(err)
	}
}
