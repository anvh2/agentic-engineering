package execution_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	issues "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// reviewDoing is a review turn that also does something to its worktree.
func reviewDoing(f *execfixture.Fixture, work func(agent.TurnSpec) error) agentmock.Response {
	review := f.Review(core.VerdictApproved, "read the diff", nil)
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
	f.Wait(t, issues.PhaseFailed)

	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, "read", nil))
	queueSuccess(f, map[string]string{"0/hello.txt": "second\n"})
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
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
	if other := f.WaitIssue(t, second, issues.PhaseInReview); other.Repositories[0].AssigneeDir == view.Repositories[0].AssigneeDir {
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
		{name: "edit", file: "hello.txt", work: func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("by the reviewer\n"), 0o600)
		}},
		{name: "add", file: "coverage.out", work: func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "coverage.out"), []byte("mode: set\n"), 0o600)
		}},
		{name: "delete", file: "hello.txt", work: func(dir string) error { return os.Remove(filepath.Join(dir, "hello.txt")) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{})
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(reviewDoing(f, func(spec agent.TurnSpec) error { return tc.work(spec.Workdir) }))
			f.Start(t)
			failed := f.Wait(t, issues.PhaseFailed)
			if failed.Error != issues.ErrStale.Error() || failed.ApprovedReview != "" || failed.ReviewRounds != 0 {
				t.Fatalf("error=%q approved=%q rounds=%d", failed.Error, failed.ApprovedReview, failed.ReviewRounds)
			}
			log := activityText(failed, "review")
			if !strings.Contains(log, tc.file) || !strings.Contains(log, failed.Repositories[0].SnapshotCommit) {
				t.Fatalf("the log must name the file and the reviewed snapshot:\n%s", log)
			}
			if _, err := f.Service.Accept(t.Context(), f.IssueID, ""); !errors.Is(err, issues.ErrNotInReview) {
				t.Fatalf("accept after a discarded verdict: %v", err)
			}
			content, err := os.ReadFile(filepath.Join(failed.Repositories[0].AssigneeDir, tc.file))
			if tc.name == "delete" != errors.Is(err, os.ErrNotExist) || string(content) == change["0/hello.txt"] {
				t.Fatalf("the runtime touched the changed file: %q %v", content, err)
			}

			queueSuccess(f, map[string]string{"0/hello.txt": "decided\n"})
			f.Start(t)
			view := f.Wait(t, issues.PhaseInReview)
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
	if failed := f.Wait(t, issues.PhaseFailed); failed.Error != erp.IssueCommitPolicy.Error() || failed.ApprovedReview != "" {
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
	f.Wait(t, issues.PhaseStopped)

	queueSuccess(f, map[string]string{"0/hello.txt": "decided\n"})
	f.Start(t)
	f.Wait(t, issues.PhaseInReview)
	if specs := f.AssigneeAdapter().Specs(); len(specs) != 2 || !strings.Contains(specs[1].Prompt, ": hello.txt") {
		t.Fatalf("the changed content was not returned to the Developer: %d turns", len(specs))
	}
}

// An execution stored with one worktree per participant continues in the
// assignee's. The reviewer's worktree stays on disk, untouched and unused.
func TestExecutionWithTwoWorktreesContinuesInTheAssigneesOne(t *testing.T) {
	for _, phase := range []issues.Phase{issues.PhaseInReview, issues.PhaseFailed, issues.PhaseStopped, issues.PhaseReviewing} {
		t.Run(string(phase), func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{})
			queueSuccess(f, change)
			f.Start(t)
			before := f.Wait(t, issues.PhaseInReview)
			legacy := make([]string, len(f.Repos))
			for i, repo := range f.Repos {
				legacy[i] = filepath.Join(repo, ".worktrees", "ae-fix-reviewer-1")
				execfixture.Git(t, repo, "worktree", "add", "--detach", legacy[i], before.Repositories[i].SnapshotCommit)
				if err := os.WriteFile(filepath.Join(legacy[i], "notes.txt"), []byte("keep\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			f.Close(t)
			storeTwoWorktrees(t, filepath.Join(f.Dir, "runtime.sqlite"), phase, legacy)
			f.Restart(t)

			reviews := 1
			if phase == issues.PhaseInReview {
				f.ReviewerAdapter().Queue(f.Reply("It still holds."))
				if _, err := f.Service.Comment(t.Context(), f.IssueID, uuid.NewString(), "@rev does it hold?"); err != nil {
					t.Fatal(err)
				}
			} else {
				f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, "read", nil))
				f.Start(t)
				reviews = 2
			}
			view := f.Wait(t, issues.PhaseInReview)
			specs := f.ReviewerAdapter().Specs()
			last := specs[len(specs)-1]
			if last.Workdir != before.Repositories[0].AssigneeDir || last.NativeSessionID != "" || !strings.Contains(last.Prompt, "Objective (from the runtime") {
				t.Fatalf("reviewer turn: workdir=%s session=%q", last.Workdir, last.NativeSessionID)
			}
			if len(view.Reviews) != reviews || len(f.AssigneeAdapter().Specs()) != 1 || view.Repositories[0].SnapshotCommit != before.Repositories[0].SnapshotCommit {
				t.Fatalf("reviews=%d assignee turns=%d", len(view.Reviews), len(f.AssigneeAdapter().Specs()))
			}
			if _, err := f.Service.Accept(t.Context(), f.IssueID, ""); err != nil {
				t.Fatal(err)
			}
			for _, dir := range legacy {
				if content, err := os.ReadFile(filepath.Join(dir, "notes.txt")); err != nil || string(content) != "keep\n" {
					t.Fatalf("the old reviewer worktree was touched: %q %v", content, err)
				}
			}
		})
	}
}

// storeTwoWorktrees rewrites a stored execution as the application saved it
// before migration 039.
func storeTwoWorktrees(t *testing.T, path string, phase issues.Phase, reviewer []string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	execute := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	var raw string
	if err := db.QueryRow(`SELECT checkpoint FROM executions`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var checkpoint map[string]any
	if err := json.Unmarshal([]byte(raw), &checkpoint); err != nil {
		t.Fatal(err)
	}
	old := make([]map[string]any, len(reviewer))
	for i, dir := range reviewer {
		old[i] = map[string]any{"Dir": dir, "GitDir": strings.TrimSpace(execfixture.Git(t, dir, "rev-parse", "--absolute-git-dir"))}
	}
	checkpoint["assignee"].(map[string]any)["checkouts"] = checkpoint["checkouts"]
	checkpoint["reviewer"].(map[string]any)["checkouts"] = old
	delete(checkpoint, "checkouts")
	checkpoint["view"].(map[string]any)["phase"] = phase
	if phase != issues.PhaseInReview {
		checkpoint["verdict"] = ""
		checkpoint["view"].(map[string]any)["approvedReview"] = ""
	}
	data, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	execute(`UPDATE executions SET phase=?, checkpoint=?`, phase, string(data))
	status := string(phase)
	if phase == issues.PhaseReviewing {
		status = "IN_PROGRESS"
	}
	execute(`UPDATE execution_attempts SET status=?`, status)
	if phase != issues.PhaseInReview {
		execute(`UPDATE issues SET status='IN_PROGRESS',record=json_set(record,'$.status','IN_PROGRESS')`)
	}
	execute(`UPDATE participants SET workdir=? WHERE duty='REVIEWER'`, reviewer[0])
	execute(`UPDATE sessions SET workdir=? WHERE participant_id IN (SELECT id FROM participants WHERE duty='REVIEWER')`, reviewer[0])
	// The database goes back to before migration 039; 040 to 042 run again too.
	for _, statement := range execfixture.BeforeTaskRemoval {
		execute(statement)
	}
	execute(`DELETE FROM schema_migrations WHERE version>=39`)
}
