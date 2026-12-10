package execution_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func ptr[T any](v T) *T { return &v }

// cumulativeUsage is a harness report of session totals.
func cumulativeUsage(kind agent.Kind, input, output int64, cost *float64) agent.Usage {
	return agent.Usage{
		Provider:          kind,
		Model:             "mock-model",
		UncachedInput:     ptr(input),
		CacheRead:         ptr(int64(0)),
		CacheWrite:        ptr(int64(0)),
		Output:            ptr(output),
		CostUSDEstimate:   cost,
		SessionCumulative: true,
	}
}

var change = map[string]string{"0/hello.txt": "after\n", "1/lib.txt": "v2\n"}

const testCriteria = "Both files are updated.\nThe test command passes."

func passingTests(kind agent.Kind) []agent.Event {
	return agentmock.CommandEvents(kind, 1, "go test ./...", true)
}

func kindOf(harness string) agent.Kind {
	if harness == team.HarnessCodex {
		return agent.Codex
	}
	return agent.Claude
}

func verification() string { return execfixture.Passed("", "go test ./...") }

// runToReview queues one successful implementation and approval.
func runToReview(t *testing.T, f *execfixture.Fixture) issues.Execution {
	t.Helper()
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	return f.Wait(t, issues.PhaseInReview)
}

func TestReworkAcceptanceAndRestartInBothDirections(t *testing.T) {
	cases := []struct {
		name     string
		assignee string
		reviewer string
	}{
		{name: "claude implements, codex reviews", assignee: team.HarnessClaude, reviewer: team.HarnessCodex},
		{name: "codex implements, claude reviews", assignee: team.HarnessCodex, reviewer: team.HarnessClaude},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{
				AssigneeHarness: tc.assignee,
				ReviewerHarness: tc.reviewer,
				Criteria:        testCriteria,
			})
			assignee, reviewer := kindOf(tc.assignee), kindOf(tc.reviewer)
			f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "draft\n"}, cumulativeUsage(assignee, 100, 10, ptr(0.01))))
			f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested,
				`[{"id":"AC-1","status":"FAILED","evidence":"lib.txt is unchanged"},{"id":"AC-2","status":"UNVERIFIED","evidence":""}]`,
				nil, cumulativeUsage(reviewer, 40, 4, nil)))
			f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(assignee, 250, 30, ptr(0.03))))
			f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(reviewer), cumulativeUsage(reviewer, 90, 9, nil)))
			f.Start(t)
			view := f.Wait(t, issues.PhaseInReview)

			if view.ReviewRounds != 2 || len(view.Reviews) != 2 || view.Reviews[0].Verdict != core.VerdictChangesRequested {
				t.Fatalf("rework not recorded: rounds=%d reviews=%+v", view.ReviewRounds, view.Reviews)
			}
			var purposes []string
			for _, run := range view.Runs {
				purposes = append(purposes, run.Purpose)
				if run.State != "SUCCEEDED" || run.NativeSessionID == "" || run.EvidenceSHA256 == "" {
					t.Fatalf("incomplete run: %+v", run)
				}
			}
			if !slices.Equal(purposes, []string{"implement", "review", "revise", "review"}) {
				t.Fatalf("runs = %v", purposes)
			}
			// The revision resumes the assignee's own session; the reviewer keeps theirs.
			if view.Runs[2].NativeSessionID != view.Runs[0].NativeSessionID || view.Runs[3].NativeSessionID != view.Runs[1].NativeSessionID {
				t.Fatalf("native sessions were not resumed: %+v", view.Runs)
			}
			// Session totals become per-run shares, attributed to the agent that ran.
			for i, want := range []int64{100, 40, 150, 50} {
				usage := view.Runs[i].Usage
				if len(usage) != 1 || usage[0].InputTokens == nil || *usage[0].InputTokens != want {
					t.Fatalf("run %d input = %+v, want %d", i, usage, want)
				}
			}
			if view.Runs[2].Usage[0].CostUSD == nil || *view.Runs[2].Usage[0].CostUSD < 0.0199 || *view.Runs[2].Usage[0].CostUSD > 0.0201 {
				t.Fatalf("revision cost share = %+v", view.Runs[2].Usage[0].CostUSD)
			}
			if view.Runs[1].Usage[0].CostUSD != nil {
				t.Fatal("an unreported cost must stay unavailable")
			}
			if len(view.Verification) != 2 || view.Verification[0].Status != "PASSED" || view.Verification[1].Status != "PASSED" {
				t.Fatalf("verification = %+v", view.Verification)
			}
			if len(view.Commands) != 1 || !view.Commands[0].Succeeded || !view.Commands[0].Test {
				t.Fatalf("observed commands = %+v", view.Commands)
			}
			for _, repository := range view.Repositories {
				if repository.Delivery != workspace.DeliveryApplies || repository.Patch == "" || repository.SnapshotCommit == "" {
					t.Fatalf("repository evidence = %+v", repository)
				}
			}
			if f.IssueStatus(t) != working.InReview {
				t.Fatalf("issue status = %s", f.IssueStatus(t))
			}

			// Each run keeps the configuration it launched with.
			for _, run := range view.Runs {
				snapshot := f.RunSnapshot(t, run.TurnID)
				if snapshot["harness"] != strings.ToUpper(run.Harness) || snapshot["username"] == "" || snapshot["instructionsDigest"] == "" {
					t.Fatalf("snapshot = %v", snapshot)
				}
				if _, ok := snapshot["assignedGroups"].([]any); !ok {
					t.Fatalf("snapshot lacks group assignments: %v", snapshot)
				}
			}
			// The retry context is much smaller than the role bootstrap it reuses.
			if first := f.AssigneeAdapter().Specs()[0]; first.Instructions == "" {
				t.Fatal("a new session must receive instructions")
			}

			f.Restart(t)
			restored := f.View(t)
			if restored.Phase != issues.PhaseInReview || len(restored.Runs) != 4 || len(restored.Messages) != len(view.Messages) ||
				len(restored.Reviews) != 2 || len(restored.Activity) < len(view.Activity) || len(restored.Commands) != 1 {
				t.Fatalf("history lost on restart: %+v", restored)
			}
			if restored.Repositories[0].Patch == "" || restored.Runs[2].Usage[0].InputTokens == nil || *restored.Runs[2].Usage[0].InputTokens != 150 {
				t.Fatal("evidence or usage lost on restart")
			}
			if _, err := f.Service.Start(context.Background(), issues.StartRequest{IssueID: f.IssueID}); err == nil {
				t.Fatal("a result in review must not start again")
			}
			accepted, err := f.Service.Accept(context.Background(), f.IssueID, "verified")
			if err != nil || accepted.Phase != issues.PhaseAccepted {
				t.Fatalf("accept after restart: %v %s", err, accepted.Phase)
			}
			if f.IssueStatus(t) != working.Done {
				t.Fatalf("issue status = %s", f.IssueStatus(t))
			}
			// DB-05: a repeated Accept, here with another note, returns the first
			// result and records nothing new, also across a restart.
			for _, restart := range []bool{false, true} {
				if restart {
					f.Restart(t)
				}
				repeated, err := f.Service.Accept(context.Background(), f.IssueID, "second click")
				if err != nil || repeated.Phase != issues.PhaseAccepted || repeated.AcceptNote != "verified" ||
					repeated.AcceptedAt != accepted.AcceptedAt || len(repeated.Activity) != len(accepted.Activity) {
					t.Fatalf("repeated accept (restart=%v): %v %+v", restart, err, repeated)
				}
			}
			f.Restart(t)
			if final := f.View(t); final.Phase != issues.PhaseAccepted || final.AcceptNote != "verified" || final.Tasks[0].Status != core.TaskAccepted {
				t.Fatalf("acceptance lost: %+v", final)
			}
		})
	}
}

func TestStopKeepsPartialWorkAndRetryResumes(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria, Heartbeat: 10 * time.Millisecond})
	started := make(chan agent.TurnSpec, 1)
	turn := f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started)
	turn.Events = agentmock.CommandEvents(f.AssigneeAdapter().Kind(), 1, "go vet ./partial", true)
	f.AssigneeAdapter().Queue(turn)
	f.Start(t)
	first := <-started

	// What the turn has done so far is durable while it still runs.
	saved := func() bool {
		records, err := f.DB.LoadExecutions(context.Background())
		if err != nil || len(records) != 1 {
			t.Fatalf("load checkpoints: %v", err)
		}
		return strings.Contains(string(records[0].Data), "go vet ./partial")
	}
	for deadline := time.Now().Add(10 * time.Second); !saved(); {
		if time.Now().After(deadline) {
			t.Fatal("the progress of a running turn was not checkpointed")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	stopped := f.Wait(t, issues.PhaseStopped)
	if len(stopped.Runs) != 1 || stopped.Runs[0].State != "INTERRUPTED" {
		t.Fatalf("runs = %+v", stopped.Runs)
	}
	if _, err := f.Core.Authenticate(context.Background(), first.Token); err == nil {
		t.Fatal("a stopped turn's credential must be revoked")
	}
	partial := filepath.Join(first.Workdir, "hello.txt")
	if content, err := os.ReadFile(partial); err != nil || string(content) != "partial\n" {
		t.Fatalf("partial work was not preserved: %q %v", content, err)
	}

	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	resumed := f.AssigneeAdapter().Specs()[1]
	if view.Attempt != 2 || resumed.Workdir != first.Workdir || resumed.NativeSessionID != first.NewSessionID || resumed.NewSessionID != "" {
		t.Fatalf("retry did not resume: attempt=%d workdir=%s session=%q first=%q", view.Attempt, resumed.Workdir, resumed.NativeSessionID, first.NewSessionID)
	}
	if !strings.Contains(resumed.Prompt, "retry in existing worktrees") || !strings.Contains(resumed.Prompt, "changed primary: hello.txt") {
		t.Fatalf("retry prompt lacks the checkpoint: %s", resumed.Prompt)
	}
}

func TestUnavailableModelCanBeReplaced(t *testing.T) {
	t.Run("before any native run", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
		f.SetResolver(func(harness, model string) (string, error) {
			if harness == team.HarnessCodex && model != "listed-model" {
				return "", errors.Join(erp.IssueModelUnavailable, &discovery.ModelUnavailableError{Requested: model, Available: []string{"listed-model"}})
			}
			return "", nil
		})
		// Preflight failures start no native turn, so they never exhaust retries.
		for attempt := 1; attempt <= 4; attempt++ {
			f.Start(t)
			view := f.Wait(t, issues.PhaseFailed)
			if view.Error != erp.IssueModelUnavailable.Error() || len(view.Runs) != 0 || view.Attempt != attempt {
				t.Fatalf("attempt %d: %q runs=%d", view.Attempt, view.Error, len(view.Runs))
			}
		}
		listed := slices.ContainsFunc(f.View(t).Activity, func(a issues.Activity) bool {
			return a.Kind == "preflight" && strings.Contains(a.Text, "available: listed-model")
		})
		if !listed {
			t.Fatal("the Director must see which models are available")
		}
		if len(f.AssigneeAdapter().Specs())+len(f.ReviewerAdapter().Specs()) != 0 {
			t.Fatal("preflight failure must not launch an agent")
		}
		reviewer := f.Reviewer
		reviewer.Model = "listed-model"
		if err := f.Agents.Save(context.Background(), []team.Profile{reviewer}); err != nil {
			t.Fatal(err)
		}
		f.SetResolver(func(harness, model string) (string, error) {
			if model == "Default" {
				return "", nil
			}
			return model, nil
		})
		view := runToReview(t, f)
		if view.Attempt != 5 || view.Reviewer.Model != "listed-model" || f.ReviewerAdapter().Specs()[0].Model != "listed-model" {
			t.Fatalf("new configuration not applied: %+v", view.Reviewer)
		}
	})

	t.Run("rejected by the provider during a turn", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{AssigneeHarness: team.HarnessCodex, ReviewerHarness: team.HarnessClaude, Criteria: testCriteria})
		f.AssigneeAdapter().Queue(agentmock.Response{
			Events: []agent.Event{agentmock.SessionEvent("thread-1")},
			Result: agent.TurnResult{NativeSessionID: "thread-1", NativeError: `Codex turn failed: {"code":"model_not_in_accessible_catalog"}`},
		})
		f.Start(t)
		failed := f.Wait(t, issues.PhaseFailed)
		if failed.Error != erp.IssueModelUnavailable.Error() {
			t.Fatalf("error = %q", failed.Error)
		}
		assignee := f.Assignee
		assignee.Model = "listed-model"
		if err := f.Agents.Save(context.Background(), []team.Profile{assignee}); err != nil {
			t.Fatal(err)
		}
		view := runToReview(t, f)
		retry := f.AssigneeAdapter().Specs()[1]
		if view.Attempt != 2 || retry.Model != "listed-model" || retry.NativeSessionID != "thread-1" ||
			retry.Workdir != f.AssigneeAdapter().Specs()[0].Workdir {
			t.Fatalf("retry = model %q session %q", retry.Model, retry.NativeSessionID)
		}
	})
}

func TestRetryKeepsScopeAndIsBounded(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	if view := f.Wait(t, issues.PhaseFailed); view.Error != erp.IssueNativeRunFailed.Error() {
		t.Fatalf("error = %q", view.Error)
	}

	ctx := context.Background()
	issue, err := f.DB.WorkingIssue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	original := issue.Criteria
	issue.Criteria = "A different scope."
	if issue, err = f.Service.SaveIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Start(ctx, issues.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueRetryChanged) {
		t.Fatalf("changed scope: %v", err)
	}
	issue.Criteria = original
	if _, err = f.Service.SaveIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		f.AssigneeAdapter().QueueNativeError("provider unavailable")
		f.Start(t)
		f.Wait(t, issues.PhaseFailed)
	}
	if _, err := f.Service.Start(ctx, issues.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueAttemptsExhausted) {
		t.Fatalf("fourth attempt: %v", err)
	}
	if got := len(f.AssigneeAdapter().Specs()); got != 3 {
		t.Fatalf("native turns = %d, want 3", got)
	}
}

func TestConcurrentStartsRunOnce(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	started := make(chan agent.TurnSpec, 8)
	f.AssigneeAdapter().Queue(f.Hang(nil, started))

	var (
		wait    sync.WaitGroup
		mu      sync.Mutex
		success int
		refused int
	)
	for range 8 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, err := f.Service.Start(context.Background(), issues.StartRequest{IssueID: f.IssueID})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				success++
			} else if errors.Is(err, issues.ErrAlreadyRunning) || errors.Is(err, erp.Conflict) {
				refused++
			} else {
				t.Errorf("unexpected start error: %v", err)
			}
		}()
	}
	wait.Wait()
	<-started
	if success != 1 || refused != 7 {
		t.Fatalf("success=%d refused=%d", success, refused)
	}
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, issues.PhaseStopped)
	if len(f.AssigneeAdapter().Specs()) != 1 {
		t.Fatalf("native turns = %d", len(f.AssigneeAdapter().Specs()))
	}
}

func TestIncompleteHandoffAndReviewGates(t *testing.T) {
	cases := []struct {
		name    string
		queue   func(*execfixture.Fixture)
		want    erp.Code
		runs    int
		rounds  int
		retried bool
	}{
		{
			name: "no handoff after a reminder",
			queue: func(f *execfixture.Fixture) {
				f.AssigneeAdapter().Queue(f.Idle())
				f.AssigneeAdapter().Queue(f.Idle())
			},
			want: erp.IssueHandoffIncomplete,
			runs: 2,
		},
		{
			name: "submitted without any change",
			queue: func(f *execfixture.Fixture) {
				f.AssigneeAdapter().Queue(f.Implement(nil))
			},
			want: erp.IssueNoChange,
			runs: 1,
		},
		{
			name: "no verdict after a reminder",
			queue: func(f *execfixture.Fixture) {
				f.AssigneeAdapter().Queue(f.Implement(change))
				f.ReviewerAdapter().Queue(f.Idle())
				f.ReviewerAdapter().Queue(f.Idle())
			},
			want: erp.IssueReviewMissing,
			runs: 3,
		},
		{
			name: "approval citing a command that never ran",
			queue: func(f *execfixture.Fixture) {
				f.AssigneeAdapter().Queue(f.Implement(change))
				f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), nil))
			},
			want:   erp.IssueUnverified,
			runs:   3, // implement, review, and one follow-up that records no better verdict
			rounds: 1,
		},
		{
			name: "approval citing a failed command",
			queue: func(f *execfixture.Fixture) {
				f.AssigneeAdapter().Queue(f.Implement(change))
				f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(),
					agentmock.CommandEvents(agent.Codex, 1, "go test ./...", false)))
			},
			want:   erp.IssueUnverified,
			runs:   3, // implement, review, and one follow-up that records no better verdict
			rounds: 1,
		},
		{
			name: "review rounds exhausted",
			queue: func(f *execfixture.Fixture) {
				for _, content := range []string{"one\n", "two\n", "three\n"} {
					f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": content}))
					f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, `[]`, nil))
				}
			},
			want:   erp.IssueReviewRounds,
			runs:   6,
			rounds: 3,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
			tc.queue(f)
			f.Start(t)
			view := f.Wait(t, issues.PhaseFailed)
			if view.Error != tc.want.Error() || len(view.Runs) != tc.runs || view.ReviewRounds != tc.rounds || view.ApprovedReview != "" {
				t.Fatalf("error=%q runs=%d rounds=%d", view.Error, len(view.Runs), view.ReviewRounds)
			}
			if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); !errors.Is(err, issues.ErrNotInReview) {
				t.Fatalf("accept without approval: %v", err)
			}
			if f.IssueStatus(t) != working.InProgress {
				t.Fatalf("issue status = %s", f.IssueStatus(t))
			}
		})
	}
}

func TestDirectorCommentsAndStaleApproval(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	reviewed := runToReview(t, f)

	// A question answered without a code change keeps the approval.
	f.AssigneeAdapter().Queue(f.Reply("It only changes the greeting."))
	id := uuid.NewString()
	result, err := f.Service.Comment(ctx, f.IssueID, id, "@dev what does this change?")
	if err != nil || result.Delivery != "started" || !slices.Equal(result.Recipients, []string{"dev"}) {
		t.Fatalf("comment: %+v %v", result, err)
	}
	view := f.Wait(t, issues.PhaseInReview)
	if view.ApprovedReview != reviewed.ApprovedReview || len(view.Runs) != 3 {
		t.Fatalf("approval changed: runs=%d", len(view.Runs))
	}
	replay, err := f.Service.Comment(ctx, f.IssueID, id, "@dev what does this change?")
	// A repeated request answers as the first one did and starts no second turn.
	if err != nil || replay.Delivery != "started" || !slices.Equal(replay.Recipients, []string{"dev"}) {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	issue, err := f.DB.WorkingIssue(ctx, f.IssueID)
	if err != nil || len(issue.Comments) != 1 {
		t.Fatalf("comments = %+v %v", issue.Comments, err)
	}

	// A code change withdraws the approval until it is handed off and reviewed.
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "again\n"}))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Comment(ctx, f.IssueID, uuid.NewString(), "@dev say it again"); err != nil {
		t.Fatal(err)
	}
	view = f.Wait(t, issues.PhaseInReview)
	if view.ApprovedReview == reviewed.ApprovedReview || view.ApprovedReview == "" || len(view.Reviews) != 2 {
		t.Fatalf("the changed code needs a new review: %+v", view.Reviews)
	}

	// An edit after approval cannot be accepted.
	if err := os.WriteFile(filepath.Join(view.Repositories[0].AssigneeDir, "hello.txt"), []byte("unreviewed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, ""); !errors.Is(err, issues.ErrStale) {
		t.Fatalf("stale acceptance: %v", err)
	}
	if after := f.View(t); after.Phase != issues.PhaseFailed || after.ApprovedReview != "" || f.IssueStatus(t) != working.InProgress {
		t.Fatalf("stale state: %s %s", after.Phase, f.IssueStatus(t))
	}
}

func TestChangedNativeSessionIsReplacedOnRetry(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	f.AssigneeAdapter().QueueNativeError("rate limited")
	// QueueNativeError reports "mock-session", not the preassigned id, which is
	// what a harness does after it silently starts another session.
	f.Start(t)
	f.Wait(t, issues.PhaseFailed)
	first := f.AssigneeAdapter().Specs()[0]

	view := runToReview(t, f)
	second := f.AssigneeAdapter().Specs()[1]
	if second.NativeSessionID != "" || second.NewSessionID == "" || second.NewSessionID == first.NewSessionID {
		t.Fatalf("expected a new session: resume=%q new=%q", second.NativeSessionID, second.NewSessionID)
	}
	if second.Workdir != first.Workdir || second.Instructions == "" || view.Attempt != 2 {
		t.Fatal("a new session keeps the workspace and receives the role instructions")
	}
	if view.Runs[0].State != "FAILED" || view.Runs[0].EndedAt == "" {
		t.Fatalf("first run not terminal: %+v", view.Runs[0])
	}
}

func TestSuccessFromAnotherSessionIsNotAccepted(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	response := f.Implement(change)
	response.Result.NativeSessionID = "someone-elses-session"
	f.AssigneeAdapter().Queue(response)
	f.Start(t)
	view := f.Wait(t, issues.PhaseFailed)
	if len(view.Runs) != 1 || view.Runs[0].State != "FAILED" || view.Error != erp.IssueNativeRunFailed.Error() {
		t.Fatalf("error=%q runs=%+v", view.Error, view.Runs)
	}
}

func TestCurrentCheckoutDeliveryPolicy(t *testing.T) {
	options := execfixture.Options{Criteria: testCriteria, Policy: working.Current}

	t.Run("delivers in place without commits", func(t *testing.T) {
		f := execfixture.New(t, options)
		head := execfixture.Git(t, f.Repos[0], "rev-parse", "HEAD")
		view := runToReview(t, f)
		for _, repository := range view.Repositories {
			if repository.AssigneeDir != repository.Path || repository.Delivery != workspace.DeliveryInPlace {
				t.Fatalf("repository = %+v", repository)
			}
		}
		content, err := os.ReadFile(filepath.Join(f.Repos[0], "hello.txt"))
		if err != nil || string(content) != "after\n" || execfixture.Git(t, f.Repos[0], "rev-parse", "HEAD") != head {
			t.Fatalf("delivery: %q %v", content, err)
		}
		if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("refuses a dirty checkout and keeps it", func(t *testing.T) {
		f := execfixture.New(t, options)
		local := filepath.Join(f.Repos[0], "notes.txt")
		if err := os.WriteFile(local, []byte("mine\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		f.Start(t)
		view := f.Wait(t, issues.PhaseFailed)
		if view.Error != erp.IssueWorkspaceDirty.Error() || len(view.Runs) != 0 {
			t.Fatalf("error = %q", view.Error)
		}
		if content, err := os.ReadFile(local); err != nil || string(content) != "mine\n" {
			t.Fatalf("local work changed: %q %v", content, err)
		}
	})

	t.Run("refuses a commit made by the agent", func(t *testing.T) {
		f := execfixture.New(t, options)
		f.AssigneeAdapter().Queue(agentmock.Response{Do: func(_ context.Context, spec agent.TurnSpec) error {
			if err := execfixture.WriteFiles(spec, map[string]string{"0/hello.txt": "after\n"}); err != nil {
				return err
			}
			execfixture.Git(t, spec.Workdir, "-c", "user.name=Agent", "-c", "user.email=agent@localhost", "commit", "-am", "agent")
			return nil
		}})
		f.Start(t)
		view := f.Wait(t, issues.PhaseFailed)
		if view.Error != erp.IssueCommitPolicy.Error() {
			t.Fatalf("error = %q", view.Error)
		}
	})
}

func TestDeliveryReportsConflicts(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.AssigneeAdapter().Queue(f.Idle())
	f.Start(t)
	f.Wait(t, issues.PhaseInReview)

	// The Director keeps working in the selected checkouts before accepting.
	if err := os.WriteFile(filepath.Join(f.Repos[0], "hello.txt"), []byte("other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	execfixture.Git(t, f.Repos[0], "-c", "user.name=D", "-c", "user.email=d@localhost", "commit", "-am", "director")
	if err := os.WriteFile(filepath.Join(f.Repos[1], "lib.txt"), []byte("local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	accepted, err := f.Service.Accept(context.Background(), f.IssueID, "")
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Repositories[0].Delivery != workspace.DeliveryConflicts || accepted.Repositories[1].Delivery != workspace.DeliveryLocalChanges {
		t.Fatalf("delivery = %s, %s", accepted.Repositories[0].Delivery, accepted.Repositories[1].Delivery)
	}
	if content, err := os.ReadFile(filepath.Join(f.Repos[1], "lib.txt")); err != nil || string(content) != "local\n" {
		t.Fatalf("local work changed: %q %v", content, err)
	}
}

func TestIssueWithoutCriteriaCanBeReviewed(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, execfixture.Passed(""), nil))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	if len(view.Verification) != 1 || view.Verification[0].Status != "PASSED" {
		t.Fatalf("verification = %+v", view.Verification)
	}
	if !strings.Contains(f.ReviewerAdapter().Specs()[0].Prompt, "AC-1 The change implements the issue as described.") {
		t.Fatal("the reviewer was not told what to verify")
	}
}

func TestMissingWorktreeBlocksRetry(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	failed := f.Wait(t, issues.PhaseFailed)
	if err := os.RemoveAll(failed.Repositories[0].AssigneeDir); err != nil {
		t.Fatal(err)
	}
	f.Start(t)
	view := f.Wait(t, issues.PhaseFailed)
	if view.Error != erp.IssueWorkspaceChanged.Error() || view.Repositories[0].AssigneeDir != failed.Repositories[0].AssigneeDir {
		t.Fatalf("error = %q", view.Error)
	}
	if _, err := os.Stat(failed.Repositories[0].AssigneeDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a missing worktree must not be recreated silently")
	}
}

func TestShutdownStopsTheRunningTurn(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
	f.Start(t)
	first := <-started
	f.Restart(t)
	view := f.View(t)
	if view.Phase != issues.PhaseStopped || view.Active || len(view.Runs) != 1 || view.Runs[0].State != "INTERRUPTED" {
		t.Fatalf("after shutdown: %s %+v", view.Phase, view.Runs)
	}
	runToReview(t, f)
	if got := f.AssigneeAdapter().Specs()[1]; got.Workdir != first.Workdir || got.NativeSessionID != first.NewSessionID {
		t.Fatalf("retry after restart: %+v", got)
	}
}

func TestEventPersistenceFailureFailsTheExecution(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		Criteria:    testCriteria,
		WriteEvents: func(context.Context, []store.ExecutionEvent) error { return errors.New("disk full") },
	})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	view := f.Wait(t, issues.PhaseFailed)
	if len(view.Runs) != 1 || view.Runs[0].State == "SUCCEEDED" {
		t.Fatalf("a run with lost evidence must not succeed: %+v", view.Runs)
	}
}

// A Reviewer that approves but cites several commands in one field leaves a
// criterion unestablished. The runtime sends the review back once, in the same
// session, and accepts the completed verification; a second incomplete approval
// still fails the issue. Found in the first native run of this product.
func TestApprovalWithUnestablishedCriteriaIsSentBackOnce(t *testing.T) {
	incomplete := execfixture.Passed("", "go test ./...; go vet ./...")
	t.Run("completed on the follow-up", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
		kind := kindOf(f.Harnesses.ReviewerHarness)
		f.AssigneeAdapter().Queue(f.Implement(change))
		f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, incomplete, passingTests(kind)))
		f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(kind)))
		f.Start(t)
		view := f.Wait(t, issues.PhaseInReview)
		var purposes []string
		for _, run := range view.Runs {
			purposes = append(purposes, run.Purpose)
		}
		if !slices.Equal(purposes, []string{"implement", "review", "complete verification"}) {
			t.Fatalf("runs = %v", purposes)
		}
		if view.Runs[1].NativeSessionID != view.Runs[2].NativeSessionID {
			t.Fatalf("the follow-up must resume the reviewer's session: %+v", view.Runs)
		}
		for _, v := range view.Verification {
			if v.Status != "PASSED" {
				t.Fatalf("criterion %s is %s", v.ID, v.Status)
			}
		}
		if view.ApprovedReview == "" || f.IssueStatus(t) != working.InReview {
			t.Fatalf("approved=%q status=%s", view.ApprovedReview, f.IssueStatus(t))
		}
	})
	t.Run("still incomplete after one follow-up", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
		kind := kindOf(f.Harnesses.ReviewerHarness)
		f.AssigneeAdapter().Queue(f.Implement(change))
		f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, incomplete, passingTests(kind)))
		f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, incomplete, passingTests(kind)))
		f.Start(t)
		view := f.Wait(t, issues.PhaseFailed)
		if view.Error != erp.IssueUnverified.Error() || len(view.Runs) != 3 || f.IssueStatus(t) == working.Done {
			t.Fatalf("error=%q runs=%d status=%s", view.Error, len(view.Runs), f.IssueStatus(t))
		}
	})
}

func TestClaudeIncreasingInvocationUsageSurvivesResume(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{AssigneeHarness: team.HarnessClaude, ReviewerHarness: team.HarnessCodex, Criteria: testCriteria})
	first := cumulativeUsage(agent.Claude, 100, 10, ptr(0.01))
	first.SessionCumulative = false
	second := cumulativeUsage(agent.Claude, 250, 30, ptr(0.03))
	second.SessionCumulative = false
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "draft\n"}, first))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"fix lib"},{"id":"AC-2","status":"UNVERIFIED"}]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change, second))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	if len(view.Runs) != 4 || len(view.Runs[2].Usage) != 1 {
		t.Fatalf("runs %+v", view.Runs)
	}
	got := view.Runs[2].Usage[0]
	if got.UncachedInput == nil || *got.UncachedInput != 250 || got.Output == nil || *got.Output != 30 || got.CostUSD == nil || *got.CostUSD != 0.03 {
		t.Fatalf("invocation undercounted: %+v", got)
	}
	if !view.Runs[2].Context.Resumed || view.Runs[2].Context.InjectedBootstrapBytes != 0 {
		t.Fatal("resume injected bootstrap")
	}
}
