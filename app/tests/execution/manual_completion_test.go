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

	store "github.com/anvh2/agentic-engineering/app/internal/store"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const completionReason = "Verified by hand; the reviewer could not run in this environment."

// failedReview leaves a failed execution that has an implementation, usage and
// messages: the reviewer ends its turn without recording a verdict.
func failedReview(t *testing.T) *execfixture.Fixture {
	t.Helper()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Idle())
	f.Start(t)
	f.Wait(t, workflowapi.PhaseFailed)
	return f
}

func boardIssue(t *testing.T, f *execfixture.Fixture) workapi.Issue {
	t.Helper()
	issue, err := f.DB.WorkingIssue(context.Background(), f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	return issue
}

// recorded is everything the failed execution left: its durable checkpoint and
// the view with runs, usage, messages, activity and delivery.
func recorded(t *testing.T, f *execfixture.Fixture) (store.ExecutionCheckpoint, string) {
	t.Helper()
	checkpoints, err := f.DB.LoadExecutions(context.Background())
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
	if issue.Status != workmodel.InProgress {
		t.Fatalf("failed issue status = %s", issue.Status)
	}
	checkpoint, view := recorded(t, f)
	unchanged := func(stage string) {
		t.Helper()
		gotCheckpoint, gotView := recorded(t, f)
		if gotCheckpoint.Phase != "FAILED" || gotCheckpoint.Version != checkpoint.Version || string(gotCheckpoint.Data) != string(checkpoint.Data) {
			t.Fatalf("%s changed the execution record: phase %s, version %d -> %d", stage, gotCheckpoint.Phase, checkpoint.Version, gotCheckpoint.Version)
		}
		if gotView != view {
			t.Fatalf("%s changed the execution view:\n%s\n%s", stage, view, gotView)
		}
	}

	done, err := f.Work.CompleteManually(ctx, f.IssueID, "  "+completionReason+"  ", issue.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != workmodel.Done || len(done.Completions) != 1 || done.Completions[0].Reason != completionReason || done.Completions[0].At == "" {
		t.Fatalf("completed issue = %s %+v", done.Status, done.Completions)
	}
	if last := done.History[len(done.History)-1]; last.From != workmodel.InProgress || last.To != workmodel.Done ||
		last.Actor != workapi.ActorDirector || !last.Override || last.Reason != completionReason || last.At == "" {
		t.Fatalf("history = %+v", done.History)
	}
	unchanged("manual completion")

	f.Restart(t)
	restored := boardIssue(t, f)
	if restored.Status != workmodel.Done || len(restored.Completions) != 1 || restored.Completions[0] != done.Completions[0] {
		t.Fatalf("after restart = %s %+v", restored.Status, restored.Completions)
	}
	unchanged("restart")

	// Nothing runs or rewrites a Done issue until the Director reopens it.
	if _, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID}); err == nil {
		t.Fatal("started a manually completed issue")
	}
	if _, err := f.Service.Stop(f.IssueID); !errors.Is(err, erp.IssueInvalid) {
		t.Fatalf("stop on a Done issue: %v", err)
	}
	unchanged("refused actions")

	restored.Status = workmodel.Todo
	reopened, err := f.Work.Save(ctx, restored)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.Status != workmodel.Todo || len(reopened.Completions) != 1 {
		t.Fatalf("reopened = %s %+v", reopened.Status, reopened.Completions)
	}
}

func TestManualCompletionReasonIsOptionalAndBounded(t *testing.T) {
	f := failedReview(t)
	ctx := context.Background()
	issue := boardIssue(t, f)
	if _, err := f.Work.CompleteManually(ctx, f.IssueID, strings.Repeat("a", 2001), issue.Revision); !errors.Is(err, erp.IssueCompletionReason) {
		t.Fatalf("oversized reason: %v", err)
	}
	if _, err := f.Work.CompleteManually(ctx, f.IssueID, completionReason, issue.Revision-1); !errors.Is(err, erp.Conflict) {
		t.Fatalf("stale revision: %v", err)
	}
	// The ordinary routes to Done keep their gates.
	forced := issue
	forced.Status = workmodel.Done
	if _, err := f.Work.Save(ctx, forced); err == nil {
		t.Fatal("a board save moved a failed issue to Done")
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, ""); !errors.Is(err, erp.IssueNotInReview) {
		t.Fatalf("accept a failed execution: %v", err)
	}
	if got := boardIssue(t, f); got.Status != workmodel.InProgress || len(got.Completions) != 0 {
		t.Fatalf("refusals changed the issue: %s %+v", got.Status, got.Completions)
	}
	done, err := f.Work.CompleteManually(ctx, f.IssueID, " \n\t ", issue.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if last := done.History[len(done.History)-1]; done.Status != workmodel.Done || !last.Override || last.Reason != "" {
		t.Fatalf("completed without a reason = %s %+v", done.Status, done.History)
	}
}

// A running execution is stopped first: the override never races a turn.
func TestManualCompletionWaitsUntilTheExecutionHasStopped(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	ctx := context.Background()
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(change, started))
	f.Start(t)
	<-started
	before := boardIssue(t, f)
	if _, err := f.Work.CompleteManually(ctx, f.IssueID, completionReason, before.Revision); !errors.Is(err, erp.IssueCompletionNotAllowed) {
		t.Fatalf("override of a running execution: %v", err)
	}
	if got := boardIssue(t, f); got.Status != before.Status || len(got.Completions) != 0 {
		t.Fatalf("refusal changed the issue: %s", got.Status)
	}
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseStopped)
	completesAndReopens(t, f, f.IssueID)
}

// reviewedResult runs an execution to an approved result that waits for the
// Director.
func reviewedResult(t *testing.T) *execfixture.Fixture {
	t.Helper()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)
	return f
}

// Done does not accept: the reviewed result keeps its phase and approval, and
// the Director can still accept it or withdraw it.
func TestManualCompletionOfAResultInReviewNeitherAcceptsNorDiscardsIt(t *testing.T) {
	ctx := context.Background()
	complete := func(t *testing.T, f *execfixture.Fixture) {
		t.Helper()
		if _, err := f.Work.CompleteManually(ctx, f.IssueID, completionReason, boardIssue(t, f).Revision); err != nil {
			t.Fatal(err)
		}
		view := f.View(t)
		if view.Phase != workflowapi.PhaseInReview || view.ApprovedReview == "" || view.AcceptedAt != "" {
			t.Fatalf("the override changed the result: %s, approved %q", view.Phase, view.ApprovedReview)
		}
	}
	t.Run("accept later", func(t *testing.T) {
		f := reviewedResult(t)
		complete(t, f)
		history := len(boardIssue(t, f).History)
		if view, err := f.Service.Accept(ctx, f.IssueID, ""); err != nil || view.Phase != workflowapi.PhaseAccepted {
			t.Fatalf("Accept() = %s, %v", view.Phase, err)
		}
		if got := boardIssue(t, f); got.Status != workmodel.Done || len(got.History) != history {
			t.Fatalf("acceptance after the override: %s %+v", got.Status, got.History)
		}
	})
	t.Run("withdraw and reopen", func(t *testing.T) {
		f := reviewedResult(t)
		complete(t, f)
		reopen := boardIssue(t, f)
		reopen.Status = workmodel.Todo
		if _, err := f.Work.Save(ctx, reopen); err == nil {
			t.Fatal("reopened beside a result that waits for the Director")
		}
		if view, err := f.Service.Stop(f.IssueID); err != nil || view.Phase != workflowapi.PhaseStopped {
			t.Fatalf("Stop() = %s, %v", view.Phase, err)
		}
		if got := boardIssue(t, f); got.Status != workmodel.Done {
			t.Fatalf("withdrawing moved the issue to %s", got.Status)
		}
		reopen = boardIssue(t, f)
		reopen.Status = workmodel.Todo
		if got, err := f.Work.Save(ctx, reopen); err != nil || got.Status != workmodel.Todo {
			t.Fatalf("reopen = %s, %v", got.Status, err)
		}
	})
}

// An accepted execution stays accepted when a reopened issue is moved to Done
// again by hand.
func TestManualCompletionOfAReopenedAcceptedIssue(t *testing.T) {
	f := reviewedResult(t)
	ctx := context.Background()
	if _, err := f.Service.Accept(ctx, f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	reopened := boardIssue(t, f)
	reopened.Status = workmodel.Todo
	if _, err := f.Work.Save(ctx, reopened); err != nil {
		t.Fatal(err)
	}
	completesAndReopens(t, f, f.IssueID)
	if view := f.View(t); view.Phase != workflowapi.PhaseAccepted {
		t.Fatalf("execution = %s", view.Phase)
	}
}

// completesAndReopens checks the override on an eligible issue: Done with the
// reason, nothing else changed, persistent across a restart and reopenable.
func completesAndReopens(t *testing.T, f *execfixture.Fixture, issueID string) {
	t.Helper()
	ctx := context.Background()
	read := func() workapi.Issue {
		t.Helper()
		issue, err := f.DB.WorkingIssue(ctx, issueID)
		if err != nil {
			t.Fatal(err)
		}
		return issue
	}
	records := func() []store.ExecutionCheckpoint {
		t.Helper()
		got, err := f.DB.LoadExecutions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	before := records()
	done, err := f.Work.CompleteManually(ctx, issueID, completionReason, read().Revision)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != workmodel.Done || len(done.Completions) != 1 || done.Completions[0].Reason != completionReason {
		t.Fatalf("completed issue = %s %+v", done.Status, done.Completions)
	}
	f.Restart(t)
	if got := read(); got.Status != workmodel.Done || len(got.Completions) != 1 {
		t.Fatalf("after restart = %s %+v", got.Status, got.Completions)
	}
	if after := records(); !reflect.DeepEqual(before, after) {
		t.Fatalf("execution records changed:\n%+v\n%+v", before, after)
	}
	reopened := read()
	reopened.Status = workmodel.Todo
	if got, err := f.Work.Save(ctx, reopened); err != nil || got.Status != workmodel.Todo || len(got.Completions) != 1 {
		t.Fatalf("reopen = %+v, %v", got, err)
	}
}

func TestManualCompletionOfAnIssueThatNeverRan(t *testing.T) {
	for _, status := range []workmodel.Status{workmodel.Backlog, workmodel.Todo} {
		t.Run(string(status), func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria})
			issue := boardIssue(t, f)
			if issue.Status != status {
				issue.Status = status
				if _, err := f.Work.Save(context.Background(), issue); err != nil {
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
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseStopped)
	completesAndReopens(t, f, f.IssueID)
}

// crashDuringImplementation rewrites the stored execution to what a process
// that died mid-turn leaves, and restarts so recovery marks it interrupted.
func crashDuringImplementation(t *testing.T, f *execfixture.Fixture) workflowapi.Execution {
	t.Helper()
	ctx := context.Background()
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, workflowapi.PhaseFailed)
	records, err := f.DB.LoadExecutions(ctx)
	if err != nil || len(records) != 1 {
		t.Fatalf("checkpoints = %d, %v", len(records), err)
	}
	record := records[0]
	var checkpoint workflow.CheckpointDocument
	if err := json.Unmarshal(record.Data, &checkpoint); err != nil {
		t.Fatal(err)
	}
	checkpoint.View.Phase = workflowapi.PhaseImplementing
	if record.Data, err = json.Marshal(checkpoint); err != nil {
		t.Fatal(err)
	}
	record.Phase = string(workflowapi.PhaseImplementing)
	if err := f.DB.SaveExecution(ctx, record); err != nil {
		t.Fatal(err)
	}
	f.Restart(t)
	view := f.View(t)
	if view.Phase != workflowapi.PhaseInterrupted {
		t.Fatalf("recovered phase = %s", view.Phase)
	}
	return view
}

func TestManualCompletionOfAnInterruptedExecutionWaitsForSurvivingProcesses(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	view := crashDuringImplementation(t, f)

	// A native process that outlived the application still holds the lease.
	gitDir := strings.TrimSpace(execfixture.Git(t, view.Repositories[0].AssigneeDir, "rev-parse", "--absolute-git-dir"))
	lease, err := agent.OpenLease(filepath.Join(gitDir, "agentic-engineering.lock"))
	if err != nil {
		t.Fatal(err)
	}
	before := boardIssue(t, f)
	if _, err := f.Work.CompleteManually(context.Background(), f.IssueID, completionReason, before.Revision); !errors.Is(err, erp.IssueWorkspaceBusy) {
		t.Fatalf("completion beside a live lease holder: %v", err)
	}
	if got := boardIssue(t, f); got.Status != before.Status || len(got.Completions) != 0 {
		t.Fatalf("refusal changed the issue: %s", got.Status)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	completesAndReopens(t, f, f.IssueID)
}

// An agent reaches the application only through MCP. Nothing there completes
// an issue, and its task tools cannot stand in for the Director.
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
	want := []string{"get_objective", "read_messages", "send_message", "submit_review"}
	if slices.Sort(names); !slices.Equal(names, want) {
		t.Fatalf("agent tools = %v, want %v", names, want)
	}
	arguments := map[string]any{"issue_id": f.IssueID, "reason": completionReason, "revision": before.Revision}
	for _, name := range []string{"complete_issue_manually", "CompleteIssueManually", "save_issue"} {
		if result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: arguments}); err == nil && !result.IsError {
			t.Fatalf("%s was accepted", name)
		}
	}
	if got := boardIssue(t, f); got.Status != before.Status || len(got.Completions) != 0 {
		t.Fatalf("an agent changed the issue: %s %+v", got.Status, got.Completions)
	}
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseStopped)
}

type bearerToken string

func (b bearerToken) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(clone)
}
