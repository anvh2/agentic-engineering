package execution_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// A review says a change is good; only the branches say it is integrated.
func TestAReviewedChangeIsIntegratedOnlyOnceEveryRepositoryHoldsAllOfIt(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	if _, err := f.Service.Integrate(ctx, f.IssueID, ""); !errors.Is(err, erp.Conflict) {
		t.Fatalf("integrating before a review err = %v, want a conflict", err)
	}
	view := runToReview(t, f)
	integrated := func() []bool {
		t.Helper()
		checks, err := f.Service.Integrate(ctx, f.IssueID, "")
		if err != nil || len(checks) != 2 {
			t.Fatalf("checks = %+v, %v; want one per changed repository", checks, err)
		}
		return []bool{checks[0].Integrated, checks[1].Integrated}
	}
	if got := integrated(); got[0] || got[1] {
		t.Fatalf("integrated = %v right after the review", got)
	}
	// Squash the first repository only, as a Lead integrating by hand does.
	merge := func(i int) string {
		t.Helper()
		execfixture.Git(t, f.Repos[i], "merge", "--squash", view.Metadata.Repositories[i].SnapshotCommit)
		execfixture.Git(t, f.Repos[i], "-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "-m", "Integrate the reviewed change")
		return strings.TrimSpace(execfixture.Git(t, f.Repos[i], "rev-parse", "HEAD"))
	}
	first := merge(0)
	if got := integrated(); !got[0] || got[1] {
		t.Fatalf("integrated = %v after one of two repositories", got)
	}
	merge(1)
	if got := integrated(); !got[0] || !got[1] {
		t.Fatalf("integrated = %v after both", got)
	}

	// The finding names the reviewed snapshot and survives a restart.
	f.Restart(t)
	stored := f.View(t)
	if stored.Phase != models.ExecutionPhaseInReview {
		t.Fatalf("phase after the restart = %s", stored.Phase)
	}
	for i, repository := range stored.Metadata.Repositories {
		if !repository.Integrated() || repository.Integration.SnapshotCommit != view.Metadata.Repositories[i].SnapshotCommit || repository.Integration.Branch == "" {
			t.Fatalf("repository %d = %+v", i, repository.Integration)
		}
	}
	if got := stored.Metadata.Repositories[0].Integration.Commit; got != first {
		t.Fatalf("integrated at %s, want %s", got, first)
	}
}
