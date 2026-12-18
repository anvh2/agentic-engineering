//go:build qarepro

package qa_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// QA-018: issue worktrees live in <repository>/.worktrees and are never
// removed, even after the reviewed change was delivered as a local commit
// or a patch. Jest and Vitest, run by the Owner in their own checkout,
// collect test files from .worktrees: the Owner's `npm test` runs every
// leftover copy and fails on an agent's unfinished work (reproduced by hand
// with Jest 30 and Vitest 4; Go, TypeScript and pytest skip dot folders).
// Once a change has been delivered, no copy of it may stay inside the
// repository folder.
func TestQA018DeliveredIssueLeavesNoWorktreeInsideTheRepository(t *testing.T) {
	for _, policy := range []models.DeliveryPolicy{models.DeliveryPolicyLocalCommits, models.DeliveryPolicyExportPatches} {
		t.Run(string(policy), func(t *testing.T) {
			ctx := context.Background()
			f := execfixture.New(t, execfixture.Options{
				Description: "Both files are updated.\nThe test command passes.",
				Delivery:    &execfixture.Delivery{Provider: qaNoRemote{}},
			})
			f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n", "1/lib.txt": "v2\n"}))
			reviewer := execfixture.KindOf(f.Harnesses.ReviewerHarness)
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed("", "go test ./..."),
				agentmock.CommandEvents(reviewer, 1, "go test ./...", true)))
			f.Start(t)
			f.Wait(t, models.ExecutionPhaseInReview)
			preview, err := f.Service.PreviewDelivery(ctx, f.IssueID, policy)
			if err != nil {
				t.Fatal(err)
			}
			choice := executionapi.DeliveryChoice{Policy: policy, PlanRevision: preview.Revision}
			if _, err := f.Service.AcceptWithDelivery(ctx, f.IssueID, "", choice); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(30 * time.Second)
			for {
				view, ok, _ := f.Deliveries.Current(ctx, f.Project, f.IssueID)
				if ok && view.Status == "COMPLETED" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("delivery never completed: %+v", view)
				}
				time.Sleep(50 * time.Millisecond)
			}
			f.WaitIdle(t)
			for _, repo := range f.Repos {
				entries, _ := os.ReadDir(filepath.Join(repo, ".worktrees"))
				if len(entries) != 0 {
					t.Errorf("%s still holds %d issue worktree(s) in .worktrees after delivery", filepath.Base(repo), len(entries))
				}
			}
		})
	}
}

type qaNoRemote struct{}

func (qaNoRemote) FindPullRequest(context.Context, remote.Repository, string) (remote.PullRequest, bool, error) {
	return remote.PullRequest{}, false, errors.New("no remote in this test")
}

func (qaNoRemote) CreateDraft(context.Context, remote.CreateRequest) (remote.PullRequest, error) {
	return remote.PullRequest{}, errors.New("no remote in this test")
}

func (qaNoRemote) Status(context.Context, remote.Repository, int) (remote.Status, error) {
	return remote.Status{}, errors.New("no remote in this test")
}
