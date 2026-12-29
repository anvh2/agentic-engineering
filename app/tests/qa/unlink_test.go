package qa_test

import (
	"context"
	"os"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Regression for QA-006 (fixed in cf1404c, e7b632a): unlinking a repository
// that holds reviewed, not yet accepted work must be refused. Saving the project succeeds, and the reviewed change can
// then no longer be delivered.
func TestQA006UnlinkKeepsReviewedWorkDeliverable(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{})
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n", "1/lib.txt": "v2\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed(""), nil))
	f.Start(t)
	review := f.Wait(t, models.ExecutionPhaseInReview)
	if len(review.Repositories) != 2 {
		t.Fatalf("repositories = %+v", review.Repositories)
	}
	worktree := review.Repositories[1].AssigneeDir

	project, err := f.DB.Project(ctx, f.Project)
	if err != nil {
		t.Fatal(err)
	}
	project.Repositories = project.Repositories[:1]
	_, saveErr := f.Projects.Save(ctx, project)
	if saveErr != nil {
		t.Logf("unlink refused: %v", saveErr)
		return // a guard is an acceptable fix
	}
	if _, err := os.Stat(worktree); err != nil {
		t.Fatalf("the reviewed worktree of the unlinked repository is gone: %v", err)
	}
	preview, err := f.Service.PreviewDelivery(ctx, f.IssueID, models.DeliveryPolicyKeepIsolated)
	if err != nil {
		t.Fatalf("unlink was accepted while %s held reviewed work, and delivery is now refused: %v", worktree, err)
	}
	if len(preview.Blockers) != 0 {
		t.Fatalf("delivery blocked after unlink: %v", preview.Blockers)
	}
}
