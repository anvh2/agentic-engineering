package execution_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const completionReason = "Verified by hand; the reviewer could not run in this environment."

func failedReview(t *testing.T) *execfixture.Fixture {
	t.Helper()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Idle())
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	return f
}

func boardIssue(t *testing.T, f *execfixture.Fixture) workapi.Issue {
	t.Helper()
	issue, err := f.DB.Issue(context.Background(), f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	return issue
}

func recorded(t *testing.T, f *execfixture.Fixture) (models.Execution, string) {
	t.Helper()
	checkpoints, err := f.DB.Executions(context.Background())
	if err != nil || len(checkpoints) != 1 {
		t.Fatalf("checkpoints = %d, %v", len(checkpoints), err)
	}
	view, err := json.Marshal(f.View(t))
	if err != nil {
		t.Fatal(err)
	}
	return checkpoints[0], string(view)
}

func TestDirectorCompletesAFailedIssueWithoutChangingItsExecution(t *testing.T) {
	f := failedReview(t)
	ctx := context.Background()
	issue := boardIssue(t, f)
	if issue.Status != models.IssueStatusInProgress {
		t.Fatalf("failed issue status = %s", issue.Status)
	}
	checkpoint, view := recorded(t, f)
	unchanged := func(stage string) {
		t.Helper()
		gotCheckpoint, gotView := recorded(t, f)
		if gotCheckpoint.Phase != models.ExecutionPhaseFailed || gotCheckpoint.Version != checkpoint.Version ||
			!reflect.DeepEqual(gotCheckpoint.Metadata, checkpoint.Metadata) {
			t.Fatalf("%s changed the execution record: phase %s, version %d -> %d", stage, gotCheckpoint.Phase, checkpoint.Version, gotCheckpoint.Version)
		}
		if gotView != view {
			t.Fatalf("%s changed the execution view:\n%s\n%s", stage, view, gotView)
		}
	}

	done, err := f.Work.CompleteManually(ctx, f.IssueID, issue.Version, "  "+completionReason+"  ")
	if err != nil {
		t.Fatal(err)
	}
	completion := execfixture.Completions(done)
	if done.Status != models.IssueStatusDone || len(completion) != 1 || completion[0].Metadata.Reason != completionReason || completion[0].CreatedAt.IsZero() {
		t.Fatalf("completed issue = %s %+v", done.Status, execfixture.Completions(done))
	}
	if last := done.Activities[len(done.Activities)-1]; last.Metadata.From != models.IssueStatusInProgress || last.Metadata.To != models.IssueStatusDone ||
		last.Actor != models.ActorHuman || last.CreatedAt.IsZero() {
		t.Fatalf("activities = %+v", done.Activities)
	}
	unchanged("manual completion")

	f.Restart(t)
	restored := boardIssue(t, f)
	if restored.Status != models.IssueStatusDone || len(execfixture.Completions(restored)) != 1 || execfixture.Completions(restored)[0] != execfixture.Completions(done)[0] {
		t.Fatalf("after restart = %s %+v", restored.Status, execfixture.Completions(restored))
	}
	unchanged("restart")

	if _, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID}); err == nil {
		t.Fatal("started a manually completed issue")
	}
	if _, err := f.Service.Stop(context.Background(), f.IssueID); !errors.Is(err, erp.IssueInvalid) {
		t.Fatalf("stop on a Done issue: %v", err)
	}
	unchanged("refused actions")

	restored.Status = models.IssueStatusTodo
	reopened, err := f.Work.Save(ctx, restored.Issue)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.Status != models.IssueStatusTodo || len(execfixture.Completions(reopened)) != 1 {
		t.Fatalf("reopened = %s %+v", reopened.Status, execfixture.Completions(reopened))
	}
}

func TestManualCompletionReasonIsOptionalAndBounded(t *testing.T) {
	f := failedReview(t)
	ctx := context.Background()
	issue := boardIssue(t, f)
	if _, err := f.Work.CompleteManually(ctx, f.IssueID, issue.Version, strings.Repeat("a", 2001)); !errors.Is(err, erp.IssueCompletionReason) {
		t.Fatalf("oversized reason: %v", err)
	}
	if _, err := f.Work.CompleteManually(ctx, f.IssueID, issue.Version-1, completionReason); !errors.Is(err, erp.Conflict) {
		t.Fatalf("stale revision: %v", err)
	}
	forced := issue
	forced.Status = models.IssueStatusDone
	if _, err := f.Work.Save(ctx, forced.Issue); err == nil {
		t.Fatal("a board save moved a failed issue to Done")
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, ""); !errors.Is(err, erp.IssueNotInReview) {
		t.Fatalf("accept a failed execution: %v", err)
	}
	if got := boardIssue(t, f); got.Status != models.IssueStatusInProgress || len(execfixture.Completions(got)) != 0 {
		t.Fatalf("refusals changed the issue: %s %+v", got.Status, execfixture.Completions(got))
	}
	done, err := f.Work.CompleteManually(ctx, f.IssueID, issue.Version, " \n\t ")
	if err != nil {
		t.Fatal(err)
	}
	if completion := execfixture.Completions(done); done.Status != models.IssueStatusDone || len(completion) != 1 || completion[0].Metadata.Reason != "" {
		t.Fatalf("completed without a reason = %s %+v", done.Status, done.Activities)
	}
}

func TestManualCompletionWaitsUntilTheExecutionHasStopped(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	ctx := context.Background()
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(change, started))
	f.Start(t)
	<-started
	before := boardIssue(t, f)
	if _, err := f.Work.CompleteManually(ctx, f.IssueID, before.Version, completionReason); !errors.Is(err, erp.IssueCompletionNotAllowed) {
		t.Fatalf("override of a running execution: %v", err)
	}
	if got := boardIssue(t, f); got.Status != before.Status || len(execfixture.Completions(got)) != 0 {
		t.Fatalf("refusal changed the issue: %s", got.Status)
	}
	if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, models.ExecutionPhaseStopped)
	completesAndReopens(t, f, f.IssueID)
}

func reviewedResult(t *testing.T) *execfixture.Fixture {
	t.Helper()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	return f
}

func TestManualCompletionOfAResultInReviewNeitherAcceptsNorDiscardsIt(t *testing.T) {
	ctx := context.Background()
	complete := func(t *testing.T, f *execfixture.Fixture) {
		t.Helper()
		if _, err := f.Work.CompleteManually(ctx, f.IssueID, boardIssue(t, f).Version, completionReason); err != nil {
			t.Fatal(err)
		}
		view := f.View(t)
		if view.Phase != models.ExecutionPhaseInReview || view.Metadata.ApprovedReview == "" || view.AcceptedAt != nil {
			t.Fatalf("the override changed the result: %s, approved %q", view.Phase, view.Metadata.ApprovedReview)
		}
	}
	t.Run("accept later", func(t *testing.T) {
		f := reviewedResult(t)
		complete(t, f)
		history := len(boardIssue(t, f).Activities)
		if view, err := f.Service.Accept(ctx, f.IssueID, ""); err != nil || view.Phase != models.ExecutionPhaseAccepted {
			t.Fatalf("Accept() = %s, %v", view.Phase, err)
		}
		if got := boardIssue(t, f); got.Status != models.IssueStatusDone || len(got.Activities) != history {
			t.Fatalf("acceptance after the override: %s %+v", got.Status, got.Activities)
		}
	})
	t.Run("withdraw and reopen", func(t *testing.T) {
		f := reviewedResult(t)
		complete(t, f)
		reopen := boardIssue(t, f)
		reopen.Status = models.IssueStatusTodo
		if _, err := f.Work.Save(ctx, reopen.Issue); err == nil {
			t.Fatal("reopened beside a result that waits for the Director")
		}
		if view, err := f.Service.Stop(context.Background(), f.IssueID); err != nil || view.Phase != models.ExecutionPhaseStopped {
			t.Fatalf("Stop() = %s, %v", view.Phase, err)
		}
		if got := boardIssue(t, f); got.Status != models.IssueStatusDone {
			t.Fatalf("withdrawing moved the issue to %s", got.Status)
		}
		reopen = boardIssue(t, f)
		reopen.Status = models.IssueStatusTodo
		if got, err := f.Work.Save(ctx, reopen.Issue); err != nil || got.Status != models.IssueStatusTodo {
			t.Fatalf("reopen = %s, %v", got.Status, err)
		}
	})
}

func TestManualCompletionOfAReopenedAcceptedIssue(t *testing.T) {
	f := reviewedResult(t)
	ctx := context.Background()
	if _, err := f.Service.Accept(ctx, f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	reopened := boardIssue(t, f)
	reopened.Status = models.IssueStatusTodo
	if _, err := f.Work.Save(ctx, reopened.Issue); err != nil {
		t.Fatal(err)
	}
	completesAndReopens(t, f, f.IssueID)
	if view := f.View(t); view.Phase != models.ExecutionPhaseAccepted {
		t.Fatalf("execution = %s", view.Phase)
	}
}

func completesAndReopens(t *testing.T, f *execfixture.Fixture, issueID int64) {
	t.Helper()
	ctx := context.Background()
	read := func() workapi.Issue {
		t.Helper()
		issue, err := f.DB.Issue(ctx, issueID)
		if err != nil {
			t.Fatal(err)
		}
		return issue
	}
	records := func() []models.Execution {
		t.Helper()
		got, err := f.DB.Executions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	before := records()
	done, err := f.Work.CompleteManually(ctx, issueID, read().Version, completionReason)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != models.IssueStatusDone || len(execfixture.Completions(done)) != 1 || execfixture.Completions(done)[0].Metadata.Reason != completionReason {
		t.Fatalf("completed issue = %s %+v", done.Status, execfixture.Completions(done))
	}
	f.Restart(t)
	if got := read(); got.Status != models.IssueStatusDone || len(execfixture.Completions(got)) != 1 {
		t.Fatalf("after restart = %s %+v", got.Status, execfixture.Completions(got))
	}
	if after := records(); !reflect.DeepEqual(before, after) {
		t.Fatalf("execution records changed:\n%+v\n%+v", before, after)
	}
	reopened := read()
	reopened.Status = models.IssueStatusTodo
	if got, err := f.Work.Save(ctx, reopened.Issue); err != nil || got.Status != models.IssueStatusTodo || len(execfixture.Completions(got)) != 1 {
		t.Fatalf("reopen = %+v, %v", got, err)
	}
}

func TestManualCompletionOfAnIssueThatNeverRan(t *testing.T) {
	for _, status := range []models.IssueStatus{models.IssueStatusBacklog, models.IssueStatusTodo} {
		t.Run(string(status), func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria})
			issue := boardIssue(t, f)
			if issue.Status != status {
				issue.Status = status
				if _, err := f.Work.Save(context.Background(), issue.Issue); err != nil {
					t.Fatal(err)
				}
			}
			completesAndReopens(t, f, f.IssueID)
		})
	}
}

func TestManualCompletionOfAStoppedExecution(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(change, started))
	f.Start(t)
	<-started
	if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, models.ExecutionPhaseStopped)
	completesAndReopens(t, f, f.IssueID)
}

func crashDuringImplementation(t *testing.T, f *execfixture.Fixture) executionapi.Execution {
	t.Helper()
	ctx := context.Background()
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	records, err := f.DB.Executions(ctx)
	if err != nil || len(records) != 1 {
		t.Fatalf("checkpoints = %d, %v", len(records), err)
	}
	record := records[0]
	attempts, err := f.DB.Attempts(ctx, record.ID)
	if err != nil || len(attempts) == 0 {
		t.Fatalf("attempts = %d, %v", len(attempts), err)
	}
	record.Phase = models.ExecutionPhaseRunning
	record.Metadata.Detail = executionapi.DetailImplementing
	if _, _, err := f.DB.SaveExecution(ctx, record, attempts[len(attempts)-1]); err != nil {
		t.Fatal(err)
	}
	f.Restart(t)
	view := f.View(t)
	if view.Phase != models.ExecutionPhaseInterrupted {
		t.Fatalf("recovered phase = %s", view.Phase)
	}
	return view
}

func TestManualCompletionOfAnInterruptedExecutionWaitsForSurvivingProcesses(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	view := crashDuringImplementation(t, f)

	gitDir := strings.TrimSpace(execfixture.Git(t, view.Repositories[0].AssigneeDir, "rev-parse", "--absolute-git-dir"))
	lease, err := agent.OpenLease(filepath.Join(gitDir, "agentic-engineering.lock"))
	if err != nil {
		t.Fatal(err)
	}
	before := boardIssue(t, f)
	if _, err := f.Work.CompleteManually(context.Background(), f.IssueID, before.Version, completionReason); !errors.Is(err, erp.IssueWorkspaceBusy) {
		t.Fatalf("completion beside a live lease holder: %v", err)
	}
	if got := boardIssue(t, f); got.Status != before.Status || len(execfixture.Completions(got)) != 0 {
		t.Fatalf("refusal changed the issue: %s", got.Status)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	completesAndReopens(t, f, f.IssueID)
}

func TestAgentsCannotCompleteAnIssueOverMCP(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, MCP: true})
	ctx := context.Background()
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(change, started))
	f.Start(t)
	spec := <-started
	before := boardIssue(t, f)

	client := sdk.NewClient(&sdk.Implementation{Name: "hostile-agent", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint:             spec.MCPURL,
		HTTPClient:           &http.Client{Transport: bearerToken(spec.Token)},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	}()
	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(listed.Tools))
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}
	want := []string{"get_objective", "read_context", "read_messages", "search_context", "send_message", "submit_review"}
	if slices.Sort(names); !slices.Equal(names, want) {
		t.Fatalf("agent tools = %v, want %v", names, want)
	}
	arguments := map[string]any{"issue_id": f.IssueID, "reason": completionReason, "revision": before.Version}
	for _, name := range []string{"complete_issue_manually", "CompleteIssueManually", "save_issue"} {
		if result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: arguments}); err == nil && !result.IsError {
			t.Fatalf("%s was accepted", name)
		}
	}
	if got := boardIssue(t, f); got.Status != before.Status || len(execfixture.Completions(got)) != 0 {
		t.Fatalf("an agent changed the issue: %s %+v", got.Status, execfixture.Completions(got))
	}
	if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, models.ExecutionPhaseStopped)
}

type bearerToken string

func (b bearerToken) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(clone)
}
