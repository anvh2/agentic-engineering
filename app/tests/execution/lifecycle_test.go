package execution_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/google/uuid"
)

func ptr[T any](v T) *T { return &v }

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

func failingTests(kind agent.Kind) []agent.Event {
	return agentmock.CommandEvents(kind, 1, "go test ./...", false)
}

func verification() string { return execfixture.Passed("", "go test ./...") }

func runToReview(t *testing.T, f *execfixture.Fixture) executionapi.Execution {
	t.Helper()
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	return f.Wait(t, models.ExecutionPhaseInReview)
}

func TestReworkAcceptanceAndRestartInBothDirections(t *testing.T) {
	cases := []struct {
		name     string
		assignee models.Harness
		reviewer models.Harness
	}{
		{
			name:     "claude implements, codex reviews",
			assignee: models.HarnessClaude,
			reviewer: models.HarnessCodex,
		},
		{
			name:     "codex implements, claude reviews",
			assignee: models.HarnessCodex,
			reviewer: models.HarnessClaude,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{
				AssigneeHarness: tc.assignee,
				ReviewerHarness: tc.reviewer,
				Description:     testCriteria,
			})
			assignee, reviewer := execfixture.KindOf(tc.assignee), execfixture.KindOf(tc.reviewer)
			f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "draft\n"}, cumulativeUsage(assignee, 100, 10, ptr(0.01))))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested,
				`[{"id":"AC-1","status":"FAILED","evidence":"lib.txt is unchanged"},{"id":"AC-2","status":"UNVERIFIED","evidence":""}]`,
				nil, cumulativeUsage(reviewer, 40, 4, nil)))
			f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(assignee, 250, 30, ptr(0.03))))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(reviewer), cumulativeUsage(reviewer, 90, 9, nil)))
			f.Start(t)
			view := f.Wait(t, models.ExecutionPhaseInReview)

			reviews := f.Reviews(t, f.IssueID)
			if view.Metadata.ReviewRounds != 2 || len(reviews) != 2 || reviews[0].Verdict != models.ReviewVerdictChangesRequested {
				t.Fatalf("rework not recorded: rounds=%d reviews=%+v", view.Metadata.ReviewRounds, reviews)
			}
			var duties []models.Duty
			for _, run := range view.Runs {
				duties = append(duties, run.Participant.Duty)
				if run.Status != models.TurnStatusSucceeded || run.NativeSessionID == "" {
					t.Fatalf("incomplete run: %+v", run)
				}
			}
			if !slices.Equal(duties, []models.Duty{models.DutyAssignee, models.DutyReviewer, models.DutyAssignee, models.DutyReviewer}) {
				t.Fatalf("runs = %v", duties)
			}
			if view.Runs[2].NativeSessionID != view.Runs[0].NativeSessionID || view.Runs[3].NativeSessionID != view.Runs[1].NativeSessionID {
				t.Fatalf("native sessions were not resumed: %+v", view.Runs)
			}
			for i, want := range []int64{100, 40, 150, 50} {
				usage := view.Runs[i].Usage
				if len(usage) != 1 || usage[0].UncachedInput == nil || *usage[0].UncachedInput != want {
					t.Fatalf("run %d input = %+v, want %d", i, usage, want)
				}
			}
			if view.Runs[2].Usage[0].CostMicroUSD == nil || *view.Runs[2].Usage[0].CostMicroUSD < 19_900 || *view.Runs[2].Usage[0].CostMicroUSD > 20_100 {
				t.Fatalf("revision cost share = %+v", view.Runs[2].Usage[0].CostMicroUSD)
			}
			if view.Runs[1].Usage[0].CostMicroUSD != nil {
				t.Fatal("an unreported cost must stay unavailable")
			}
			if len(view.Commands) != 1 || !view.Commands[0].Succeeded || !view.Commands[0].Test {
				t.Fatalf("observed commands = %+v", view.Commands)
			}
			for _, repository := range view.Repositories {
				if repository.Delivery != workspace.DeliveryApplies || repository.Patch == "" || repository.Checkout.SnapshotCommit == "" {
					t.Fatalf("repository evidence = %+v", repository)
				}
			}
			if f.IssueStatus(t) != models.IssueStatusInReview {
				t.Fatalf("issue status = %s", f.IssueStatus(t))
			}

			for _, run := range view.Runs {
				if run.Participant.Harness == "" || run.Participant.AgentID == 0 || run.Participant.Username == "" {
					t.Fatalf("run participant = %+v", run.Participant)
				}
			}
			if first := f.AssigneeAdapter().Specs()[0]; first.Instructions == "" {
				t.Fatal("a new session must receive instructions")
			}

			f.Restart(t)
			restored := f.View(t)
			if restored.Phase != models.ExecutionPhaseInReview || len(restored.Runs) != 4 ||
				len(f.Reviews(t, f.IssueID)) != 2 || len(restored.Commands) != 1 {
				t.Fatalf("history lost on restart: %+v", restored)
			}
			if restored.Repositories[0].Patch == "" || restored.Runs[2].Usage[0].UncachedInput == nil || *restored.Runs[2].Usage[0].UncachedInput != 150 {
				t.Fatal("evidence or usage lost on restart")
			}
			if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID}); err == nil {
				t.Fatal("a result in review must not start again")
			}
			accepted, err := f.Service.Accept(context.Background(), f.IssueID, "verified")
			if err != nil || accepted.Phase != models.ExecutionPhaseAccepted {
				t.Fatalf("accept after restart: %v %s", err, accepted.Phase)
			}
			if f.IssueStatus(t) != models.IssueStatusDone {
				t.Fatalf("issue status = %s", f.IssueStatus(t))
			}
			for _, restart := range []bool{false, true} {
				if restart {
					f.Restart(t)
				}
				repeated, err := f.Service.Accept(context.Background(), f.IssueID, "second click")
				if err != nil || repeated.Phase != models.ExecutionPhaseAccepted || repeated.Metadata.AcceptNote != "verified" ||
					!reflect.DeepEqual(repeated.AcceptedAt, accepted.AcceptedAt) {
					t.Fatalf("repeated accept (restart=%v): %v %+v", restart, err, repeated)
				}
			}
			f.Restart(t)
			if final := f.View(t); final.Phase != models.ExecutionPhaseAccepted || final.Metadata.AcceptNote != "verified" {
				t.Fatalf("acceptance lost: %+v", final)
			}
		})
	}
}

func TestStopKeepsPartialWorkAndRetryResumes(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	started := make(chan agent.TurnSpec, 1)
	turn := f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started)
	turn.Events = agentmock.CommandEvents(f.AssigneeAdapter().Kind(), 1, "go vet ./partial", true)
	f.AssigneeAdapter().Queue(turn)
	running := f.Start(t)
	first := <-started

	saved := func() bool {
		events, err := f.DB.RecentExecutionEvents(context.Background(), running.ID, 10)
		if err != nil {
			t.Fatalf("load events: %v", err)
		}
		for _, event := range events {
			for _, observation := range event.Payload {
				if observation.Command == "go vet ./partial" {
					return true
				}
			}
		}
		return false
	}
	for deadline := time.Now().Add(10 * time.Second); !saved(); {
		if time.Now().After(deadline) {
			t.Fatal("the progress of a running turn was not checkpointed")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
		t.Fatal(err)
	}
	stopped := f.Wait(t, models.ExecutionPhaseStopped)
	if len(stopped.Runs) != 1 || stopped.Runs[0].Status != "INTERRUPTED" {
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
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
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
		f := execfixture.New(t, execfixture.Options{Description: testCriteria})
		f.SetResolver(func(harness models.Harness, model string) (string, error) {
			if harness == models.HarnessCodex && model != "listed-model" {
				return "", errors.Join(erp.IssueModelUnavailable, &discovery.ModelUnavailableError{Requested: model, Available: []string{"listed-model"}})
			}
			return "", nil
		})
		for attempt := 1; attempt <= 4; attempt++ {
			f.Start(t)
			view := f.Wait(t, models.ExecutionPhaseFailed)
			if view.Metadata.Error != erp.IssueModelUnavailable.Error() || len(view.Runs) != 0 || view.Attempt != attempt {
				t.Fatalf("attempt %d: %q runs=%d", view.Attempt, view.Metadata.Error, len(view.Runs))
			}
		}
		listed := slices.ContainsFunc(f.Notes(t, f.IssueID), func(note execfixture.Note) bool {
			return note.Kind == "preflight" && strings.Contains(note.Text, "available: listed-model")
		})
		if !listed {
			t.Fatal("the Director must see which models are available")
		}
		if len(f.AssigneeAdapter().Specs())+len(f.ReviewerAdapter().Specs()) != 0 {
			t.Fatal("preflight failure must not launch an agent")
		}
		reviewer := f.Reviewer
		reviewer.Model = "listed-model"
		if _, err := f.Agents.SaveAgent(context.Background(), reviewer); err != nil {
			t.Fatal(err)
		}
		f.SetResolver(func(_ models.Harness, model string) (string, error) {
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
		f := execfixture.New(t, execfixture.Options{
			AssigneeHarness: models.HarnessCodex,
			ReviewerHarness: models.HarnessClaude,
			Description:     testCriteria,
		})
		f.AssigneeAdapter().Queue(agentmock.Response{
			Events: []agent.Event{agentmock.SessionEvent("thread-1")},
			Result: agent.TurnResult{
				NativeSessionID: "thread-1",
				NativeError:     `Codex turn failed: {"code":"model_not_in_accessible_catalog"}`,
			},
		})
		f.Start(t)
		failed := f.Wait(t, models.ExecutionPhaseFailed)
		if failed.Metadata.Error != erp.IssueModelUnavailable.Error() {
			t.Fatalf("error = %q", failed.Metadata.Error)
		}
		assignee := f.Assignee
		assignee.Model = "listed-model"
		if _, err := f.Agents.SaveAgent(context.Background(), assignee); err != nil {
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
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	if view := f.Wait(t, models.ExecutionPhaseFailed); view.Metadata.Error != erp.IssueNativeRunFailed.Error() {
		t.Fatalf("error = %q", view.Metadata.Error)
	}

	ctx := context.Background()
	issue, err := f.DB.Issue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	issue.Scope.BaseBranch = "main"
	if issue, err = f.Work.Save(ctx, issue.Issue); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueRetryChanged) {
		t.Fatalf("changed scope: %v", err)
	}
	issue.Scope.BaseBranch = ""
	if _, err = f.Work.Save(ctx, issue.Issue); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		f.AssigneeAdapter().QueueNativeError("provider unavailable")
		f.Start(t)
		f.Wait(t, models.ExecutionPhaseFailed)
	}
	if _, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueAttemptsExhausted) {
		t.Fatalf("fourth attempt: %v", err)
	}
	if got := len(f.AssigneeAdapter().Specs()); got != 3 {
		t.Fatalf("native turns = %d, want 3", got)
	}
}

func TestConcurrentStartsRunOnce(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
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
			_, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				success++
			} else if errors.Is(err, erp.IssueRunning) || errors.Is(err, erp.Conflict) {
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
	if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, models.ExecutionPhaseStopped)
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
			name: "the assignee reports that it is blocked",
			queue: func(f *execfixture.Fixture) {
				blocked := f.Implement(change)
				blocked.Result.FinalText = "\nBLOCKED: the registry is unreachable\nThe files are written but not checked."
				f.AssigneeAdapter().Queue(blocked)
			},
			want: erp.IssueHandoffIncomplete,
			runs: 1,
		},
		{
			name: "a turn that ends without any change",
			queue: func(f *execfixture.Fixture) {
				f.AssigneeAdapter().Queue(f.Implement(nil))
			},
			want: erp.IssueNoChange,
			runs: 1,
		},
		{
			name: "a review without a verdict",
			queue: func(f *execfixture.Fixture) {
				f.AssigneeAdapter().Queue(f.Implement(change))
				f.ReviewerAdapter().Queue(f.Idle())
			},
			want: erp.IssueReviewMissing,
			runs: 2,
		},
		{
			name: "review rounds exhausted",
			queue: func(f *execfixture.Fixture) {
				for _, content := range []string{"one\n", "two\n", "three\n"} {
					f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": content}))
					f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, `[]`, nil))
				}
			},
			want:   erp.IssueReviewRounds,
			runs:   6,
			rounds: 3,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria})
			tc.queue(f)
			f.Start(t)
			view := f.Wait(t, models.ExecutionPhaseFailed)
			if view.Metadata.Error != tc.want.Error() || len(view.Runs) != tc.runs || view.Metadata.ReviewRounds != tc.rounds || view.Metadata.ApprovedReview != "" {
				t.Fatalf("error=%q runs=%d rounds=%d", view.Metadata.Error, len(view.Runs), view.Metadata.ReviewRounds)
			}
			if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); !errors.Is(err, erp.IssueNotInReview) {
				t.Fatalf("accept without approval: %v", err)
			}
			if f.IssueStatus(t) != models.IssueStatusInProgress {
				t.Fatalf("issue status = %s", f.IssueStatus(t))
			}
		})
	}
}

func TestDirectorCommentsAndStaleApproval(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewed := runToReview(t, f)

	f.AssigneeAdapter().Queue(f.Reply("It only changes the greeting."))
	id := uuid.NewString()
	result, err := f.Service.Comment(ctx, f.IssueID, id, "@dev what does this change?")
	if err != nil || result.Disposition != "started" || !slices.Equal(result.Recipients, []string{"dev"}) {
		t.Fatalf("comment: %+v %v", result, err)
	}
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if view.Metadata.ApprovedReview != reviewed.Metadata.ApprovedReview || len(view.Runs) != 3 {
		t.Fatalf("approval changed: runs=%d", len(view.Runs))
	}
	replay, err := f.Service.Comment(ctx, f.IssueID, id, "@dev what does this change?")
	if err != nil || replay.Disposition != "queued" || !slices.Equal(replay.Recipients, []string{"dev"}) {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	issue, err := f.DB.Issue(ctx, f.IssueID)
	if err != nil || len(issue.Comments) != 1 {
		t.Fatalf("comments = %+v %v", issue.Comments, err)
	}

	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "again\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Comment(ctx, f.IssueID, uuid.NewString(), "@dev say it again"); err != nil {
		t.Fatal(err)
	}
	view = f.Wait(t, models.ExecutionPhaseInReview)
	if reviews := f.Reviews(t, f.IssueID); view.Metadata.ApprovedReview == reviewed.Metadata.ApprovedReview || view.Metadata.ApprovedReview == "" || len(reviews) != 2 {
		t.Fatalf("the changed code needs a new review: %+v", reviews)
	}

	if err := os.WriteFile(filepath.Join(view.Repositories[0].AssigneeDir, "hello.txt"), []byte("unreviewed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, ""); !errors.Is(err, erp.IssueStale) {
		t.Fatalf("stale acceptance: %v", err)
	}
	if after := f.View(t); after.Phase != models.ExecutionPhaseFailed || after.Metadata.ApprovedReview != "" || f.IssueStatus(t) != models.IssueStatusInProgress {
		t.Fatalf("stale state: %s %s", after.Phase, f.IssueStatus(t))
	}
}

func TestChangedNativeSessionIsReplacedOnRetry(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().QueueNativeError("rate limited")
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	first := f.AssigneeAdapter().Specs()[0]

	view := runToReview(t, f)
	second := f.AssigneeAdapter().Specs()[1]
	if second.NativeSessionID != "" || second.NewSessionID == "" || second.NewSessionID == first.NewSessionID {
		t.Fatalf("expected a new session: resume=%q new=%q", second.NativeSessionID, second.NewSessionID)
	}
	if second.Workdir != first.Workdir || second.Instructions == "" || view.Attempt != 2 {
		t.Fatal("a new session keeps the workspace and receives the role instructions")
	}
	if view.Runs[0].Status != models.TurnStatusFailed || view.Runs[0].EndedAt == nil {
		t.Fatalf("first run not terminal: %+v", view.Runs[0])
	}
}

func TestSuccessFromAnotherSessionIsNotAccepted(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	response := f.Implement(change)
	response.Result.NativeSessionID = "someone-elses-session"
	f.AssigneeAdapter().Queue(response)
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseFailed)
	if len(view.Runs) != 1 || view.Runs[0].Status != "FAILED" || view.Metadata.Error != erp.IssueNativeRunFailed.Error() {
		t.Fatalf("error=%q runs=%+v", view.Metadata.Error, view.Runs)
	}
}

func TestCurrentCheckoutDeliveryPolicy(t *testing.T) {
	options := execfixture.Options{Description: testCriteria, Policy: models.WorkspacePolicyCurrent}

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
		view := f.Wait(t, models.ExecutionPhaseFailed)
		if view.Metadata.Error != erp.IssueWorkspaceDirty.Error() || len(view.Runs) != 0 {
			t.Fatalf("error = %q", view.Metadata.Error)
		}
		if content, err := os.ReadFile(local); err != nil || string(content) != "mine\n" {
			t.Fatalf("local work changed: %q %v", content, err)
		}
	})

	t.Run("refuses a commit made by the agent", func(t *testing.T) {
		f := execfixture.New(t, options)
		f.AssigneeAdapter().Queue(agentmock.Response{
			Do: func(_ context.Context, spec agent.TurnSpec) error {
				if err := execfixture.WriteFiles(spec, map[string]string{"0/hello.txt": "after\n"}); err != nil {
					return err
				}
				execfixture.Git(t, spec.Workdir, "-c", "user.name=Agent", "-c", "user.email=agent@localhost", "commit", "-am", "agent")
				return nil
			},
		})
		f.Start(t)
		view := f.Wait(t, models.ExecutionPhaseFailed)
		if view.Metadata.Error != erp.IssueCommitPolicy.Error() {
			t.Fatalf("error = %q", view.Metadata.Error)
		}
	})
}

func TestDeliveryReportsConflicts(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.AssigneeAdapter().Queue(f.Idle())
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)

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

func TestMissingWorktreeBlocksRetry(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	failed := f.Wait(t, models.ExecutionPhaseFailed)
	if err := os.RemoveAll(failed.Repositories[0].AssigneeDir); err != nil {
		t.Fatal(err)
	}
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseFailed)
	if view.Metadata.Error != erp.IssueWorkspaceChanged.Error() || view.Repositories[0].AssigneeDir != failed.Repositories[0].AssigneeDir {
		t.Fatalf("error = %q", view.Metadata.Error)
	}
	if _, err := os.Stat(failed.Repositories[0].AssigneeDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a missing worktree must not be recreated silently")
	}
}

func TestShutdownStopsTheRunningTurn(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
	f.Start(t)
	first := <-started
	f.Restart(t)
	view := f.View(t)
	if view.Phase != models.ExecutionPhaseStopped || view.Active || len(view.Runs) != 1 || view.Runs[0].Status != "INTERRUPTED" {
		t.Fatalf("after shutdown: %s %+v", view.Phase, view.Runs)
	}
	runToReview(t, f)
	if got := f.AssigneeAdapter().Specs()[1]; got.Workdir != first.Workdir || got.NativeSessionID != first.NewSessionID {
		t.Fatalf("retry after restart: %+v", got)
	}
}

func TestEventPersistenceFailureFailsTheExecution(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		WriteEvents: func(context.Context, []models.ExecutionEvent) error { return errors.New("disk full") },
	})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseFailed)
	if len(view.Runs) != 1 || view.Runs[0].Status == "SUCCEEDED" {
		t.Fatalf("a run with lost evidence must not succeed: %+v", view.Runs)
	}
}

func TestClaudeIncreasingInvocationUsageSurvivesResume(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: models.HarnessClaude,
		ReviewerHarness: models.HarnessCodex,
		Description:     testCriteria,
	})
	first := cumulativeUsage(agent.Claude, 100, 10, ptr(0.01))
	first.SessionCumulative = false
	second := cumulativeUsage(agent.Claude, 250, 30, ptr(0.03))
	second.SessionCumulative = false
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "draft\n"}, first))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"fix lib"},{"id":"AC-2","status":"UNVERIFIED"}]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change, second))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if len(view.Runs) != 4 || len(view.Runs[2].Usage) != 1 {
		t.Fatalf("runs %+v", view.Runs)
	}
	got := view.Runs[2].Usage[0]
	if got.UncachedInput == nil || *got.UncachedInput != 250 || got.Output == nil || *got.Output != 30 || got.CostMicroUSD == nil || *got.CostMicroUSD != 30_000 {
		t.Fatalf("invocation undercounted: %+v", got)
	}
	if view.Runs[2].NativeSessionID == "" || view.Runs[2].NativeSessionID != view.Runs[0].NativeSessionID {
		t.Fatal("resume lost the native session")
	}
}
