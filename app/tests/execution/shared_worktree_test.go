package execution_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// reviewDoing is a review turn that also does something to its worktree.
func reviewDoing(f *execfixture.Fixture, work func(agent.TurnSpec) error) agentmock.Response {
	review := f.Review(collmodel.VerdictApproved, "read the diff", nil)
	record := review.Do
	review.Do = func(ctx context.Context, spec agent.TurnSpec) error {
		return errors.Join(work(spec), record(ctx, spec))
	}
	return review
}

func TestParticipantsShareOneWorktreePerRepository(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, workflowapi.PhaseFailed)

	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, "read", nil))
	queueSuccess(f, map[string]string{"0/hello.txt": "second\n"})
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	specs := slices.Concat(f.AssigneeAdapter().Specs(), f.ReviewerAdapter().Specs())
	if len(specs) != 5 {
		t.Fatalf("%d turns, want 5", len(specs))
	}
	for _, spec := range specs {
		if spec.Workdir != view.Repositories[0].AssigneeDir || spec.AddDirs[0] != view.Repositories[1].AssigneeDir {
			t.Fatalf("a turn left the shared worktrees: %s %v", spec.Workdir, spec.AddDirs)
		}
	}
	for _, repo := range f.Repos {
		if got := worktreeCount(t, repo); got != 2 {
			t.Fatalf("%s has %d worktrees, want its own and one for the issue", repo, got)
		}
	}

	second := f.AddIssue(t, f.Project, "FIX2")
	queueSuccess(f, change)
	f.StartIssue(t, second, false)
	if other := f.WaitIssue(t, second, workflowapi.PhaseInReview); other.Repositories[0].AssigneeDir == view.Repositories[0].AssigneeDir {
		t.Fatal("two issues share a worktree")
	}
}

// Whatever a reviewer changes, its verdict does not count, the files stay as
// they are, and the Developer decides about them before a new review.
func TestChangeDuringReviewDiscardsTheVerdict(t *testing.T) {
	for _, tc := range []struct {
		name, file string
		work       func(dir string) error
	}{
		{
			name: "edit",
			file: "hello.txt",
			work: func(dir string) error {
				return os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("by the reviewer\n"), 0o600)
			},
		},
		{
			name: "add",
			file: "coverage.out",
			work: func(dir string) error {
				return os.WriteFile(filepath.Join(dir, "coverage.out"), []byte("mode: set\n"), 0o600)
			},
		},
		{
			name: "delete",
			file: "hello.txt",
			work: func(dir string) error { return os.Remove(filepath.Join(dir, "hello.txt")) },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{})
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(reviewDoing(f, func(spec agent.TurnSpec) error { return tc.work(spec.Workdir) }))
			f.Start(t)
			failed := f.Wait(t, workflowapi.PhaseFailed)
			if failed.Error != erp.IssueStale.Error() || failed.ApprovedReview != "" || failed.ReviewRounds != 0 {
				t.Fatalf("error=%q approved=%q rounds=%d", failed.Error, failed.ApprovedReview, failed.ReviewRounds)
			}
			log := activityText(failed, "review")
			if !strings.Contains(log, tc.file) || !strings.Contains(log, failed.Repositories[0].SnapshotCommit) {
				t.Fatalf("the log must name the file and the reviewed snapshot:\n%s", log)
			}
			if _, err := f.Service.Accept(t.Context(), f.IssueID, ""); !errors.Is(err, erp.IssueNotInReview) {
				t.Fatalf("accept after a discarded verdict: %v", err)
			}
			content, err := os.ReadFile(filepath.Join(failed.Repositories[0].AssigneeDir, tc.file))
			if tc.name == "delete" != errors.Is(err, os.ErrNotExist) || string(content) == change["0/hello.txt"] {
				t.Fatalf("the runtime touched the changed file: %q %v", content, err)
			}

			queueSuccess(f, map[string]string{"0/hello.txt": "decided\n"})
			f.Start(t)
			view := f.Wait(t, workflowapi.PhaseInReview)
			specs := f.AssigneeAdapter().Specs()
			if len(specs) != 2 || !strings.Contains(specs[1].Prompt, "changed after the runtime captured your last turn") || !strings.Contains(specs[1].Prompt, tc.file) {
				t.Fatalf("the Developer was not told about the change: %d turns", len(specs))
			}
			if view.Repositories[0].SnapshotCommit == failed.Repositories[0].SnapshotCommit {
				t.Fatal("the changed content needs a new snapshot")
			}
		})
	}
}

func TestCommitDuringReviewIsRefused(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(reviewDoing(f, func(spec agent.TurnSpec) error {
		execfixture.Git(t, spec.Workdir, "-c", "user.name=R", "-c", "user.email=r@localhost", "commit", "-am", "reviewer")
		return nil
	}))
	f.Start(t)
	if failed := f.Wait(t, workflowapi.PhaseFailed); failed.Error != erp.IssueCommitPolicy.Error() || failed.ApprovedReview != "" {
		t.Fatalf("error=%q approved=%q", failed.Error, failed.ApprovedReview)
	}
}

// A review that is stopped after it changed something is not resumed on the
// changed content as if the assignee had handed that off.
func TestStoppedReviewThatChangedFilesReturnsToTheDeveloper(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "half a thought\n"}, started))
	f.Start(t)
	<-started
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseStopped)

	queueSuccess(f, map[string]string{"0/hello.txt": "decided\n"})
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)
	if specs := f.AssigneeAdapter().Specs(); len(specs) != 2 || !strings.Contains(specs[1].Prompt, ": hello.txt") {
		t.Fatalf("the changed content was not returned to the Developer: %d turns", len(specs))
	}
}
