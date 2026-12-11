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

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/store"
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
	f.Wait(t, issues.PhaseFailed)
	return f
}

func boardIssue(t *testing.T, f *execfixture.Fixture) working.Issue {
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
	if issue.Status != working.InProgress {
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

	done, err := f.Service.CompleteManually(ctx, f.IssueID, "  "+completionReason+"  ", issue.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != working.Done || len(done.Completions) != 1 || done.Completions[0].Reason != completionReason || done.Completions[0].At == "" {
		t.Fatalf("completed issue = %s %+v", done.Status, done.Completions)
	}
	unchanged("manual completion")

	f.Restart(t)
	restored := boardIssue(t, f)
	if restored.Status != working.Done || len(restored.Completions) != 1 || restored.Completions[0] != done.Completions[0] {
		t.Fatalf("after restart = %s %+v", restored.Status, restored.Completions)
	}
	unchanged("restart")

	// Nothing runs or rewrites a Done issue until the Director reopens it.
	if _, err := f.Service.Start(ctx, issues.StartRequest{IssueID: f.IssueID}); err == nil {
		t.Fatal("started a manually completed issue")
	}
	if _, err := f.Service.Stop(f.IssueID); !errors.Is(err, erp.IssueInvalid) {
		t.Fatalf("stop on a Done issue: %v", err)
	}
	unchanged("refused actions")

	restored.Status = working.Todo
	reopened, err := f.Service.SaveIssue(ctx, restored)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.Status != working.Todo || len(reopened.Completions) != 1 {
		t.Fatalf("reopened = %s %+v", reopened.Status, reopened.Completions)
	}
}

func TestManualCompletionIsRefusedWithoutAReasonOrARecordedFailure(t *testing.T) {
	f := failedReview(t)
	ctx := context.Background()
	issue := boardIssue(t, f)
	for name, reason := range map[string]string{"empty": "", "blank": " \n\t ", "oversized": strings.Repeat("a", 2001)} {
		if _, err := f.Service.CompleteManually(ctx, f.IssueID, reason, issue.Revision); !errors.Is(err, erp.IssueCompletionReason) {
			t.Fatalf("%s reason: %v", name, err)
		}
	}
	if _, err := f.Service.CompleteManually(ctx, f.IssueID, completionReason, issue.Revision-1); !errors.Is(err, erp.Conflict) {
		t.Fatalf("stale revision: %v", err)
	}
	// The ordinary routes to Done keep their gates.
	forced := issue
	forced.Status = working.Done
	if _, err := f.Service.SaveIssue(ctx, forced); err == nil {
		t.Fatal("a board save moved a failed issue to Done")
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, ""); !errors.Is(err, erp.IssueNotInReview) {
		t.Fatalf("accept a failed execution: %v", err)
	}
	if got := boardIssue(t, f); got.Status != working.InProgress || len(got.Completions) != 0 {
		t.Fatalf("refusals changed the issue: %s %+v", got.Status, got.Completions)
	}
}

func TestManualCompletionIsRefusedWhileActiveReviewedOrAccepted(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	ctx := context.Background()
	refused := func(stage string, want error) {
		t.Helper()
		before := boardIssue(t, f)
		if _, err := f.Service.CompleteManually(ctx, f.IssueID, completionReason, before.Revision); !errors.Is(err, want) {
			t.Fatalf("%s: %v", stage, err)
		}
		if got := boardIssue(t, f); got.Status != before.Status || len(got.Completions) != 0 {
			t.Fatalf("%s changed the issue: %s", stage, got.Status)
		}
	}

	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(change, started))
	f.Start(t)
	<-started
	refused("active execution", erp.IssueRunning)
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, issues.PhaseStopped)

	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, issues.PhaseInReview)
	refused("result in review", erp.IssueCompletionNotAllowed)

	if _, err := f.Service.Accept(ctx, f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	refused("accepted issue", erp.IssueCompletionNotAllowed)
	// A reopened accepted issue has an accepted execution, not an eligible one.
	reopened := boardIssue(t, f)
	reopened.Status = working.Todo
	if _, err := f.Service.SaveIssue(ctx, reopened); err != nil {
		t.Fatal(err)
	}
	refused("reopened accepted issue", erp.IssueCompletionNotAllowed)
}

// completesAndReopens checks the override on an eligible issue: Done with the
// reason, nothing else changed, persistent across a restart and reopenable.
func completesAndReopens(t *testing.T, f *execfixture.Fixture, issueID string) {
	t.Helper()
	ctx := context.Background()
	read := func() working.Issue {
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
	done, err := f.Service.CompleteManually(ctx, issueID, completionReason, read().Revision)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != working.Done || len(done.Completions) != 1 || done.Completions[0].Reason != completionReason {
		t.Fatalf("completed issue = %s %+v", done.Status, done.Completions)
	}
	f.Restart(t)
	if got := read(); got.Status != working.Done || len(got.Completions) != 1 {
		t.Fatalf("after restart = %s %+v", got.Status, got.Completions)
	}
	if after := records(); !reflect.DeepEqual(before, after) {
		t.Fatalf("execution records changed:\n%+v\n%+v", before, after)
	}
	reopened := read()
	reopened.Status = working.Todo
	if got, err := f.Service.SaveIssue(ctx, reopened); err != nil || got.Status != working.Todo || len(got.Completions) != 1 {
		t.Fatalf("reopen = %+v, %v", got, err)
	}
}

func TestManualCompletionOfAnIssueThatNeverRan(t *testing.T) {
	for _, status := range []working.Status{working.Backlog, working.Todo} {
		t.Run(string(status), func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria})
			issue := boardIssue(t, f)
			if issue.Status != status {
				issue.Status = status
				if _, err := f.Service.SaveIssue(context.Background(), issue); err != nil {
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
	f.Wait(t, issues.PhaseStopped)
	completesAndReopens(t, f, f.IssueID)
}

// crashDuringImplementation rewrites the stored execution to what a process
// that died mid-turn leaves, and restarts so recovery marks it interrupted.
func crashDuringImplementation(t *testing.T, f *execfixture.Fixture) issues.Execution {
	t.Helper()
	ctx := context.Background()
	f.AssigneeAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	f.Wait(t, issues.PhaseFailed)
	records, err := f.DB.LoadExecutions(ctx)
	if err != nil || len(records) != 1 {
		t.Fatalf("checkpoints = %d, %v", len(records), err)
	}
	record := records[0]
	var checkpoint issues.ExecutionCheckpoint
	if err := json.Unmarshal(record.Data, &checkpoint); err != nil {
		t.Fatal(err)
	}
	checkpoint.View.Phase = issues.PhaseImplementing
	if record.Data, err = json.Marshal(checkpoint); err != nil {
		t.Fatal(err)
	}
	record.Phase = string(issues.PhaseImplementing)
	if err := f.DB.SaveExecution(ctx, record); err != nil {
		t.Fatal(err)
	}
	f.Restart(t)
	view := f.View(t)
	if view.Phase != issues.PhaseInterrupted {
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
	if _, err := f.Service.CompleteManually(context.Background(), f.IssueID, completionReason, before.Revision); !errors.Is(err, erp.IssueWorkspaceBusy) {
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
	want := []string{"claim_task", "get_objective", "read_messages", "send_message", "submit_review", "update_task"}
	if slices.Sort(names); !slices.Equal(names, want) {
		t.Fatalf("agent tools = %v, want %v", names, want)
	}
	arguments := map[string]any{"issue_id": f.IssueID, "reason": completionReason, "revision": before.Revision}
	for _, name := range []string{"complete_issue_manually", "CompleteIssueManually", "save_issue"} {
		if result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: arguments}); err == nil && !result.IsError {
			t.Fatalf("%s was accepted", name)
		}
	}
	var objective core.ObjectiveView
	if err := f.WithCollaborator(ctx, spec, func(c execfixture.Collaborator) error {
		if objective, err = c.Objective(ctx); err != nil {
			return err
		}
		task := objective.Tasks[0]
		for _, status := range []core.TaskStatus{"ACCEPTED", "DONE"} {
			if err := c.Update(ctx, task.ID, task.Revision, status, "done"); err == nil {
				t.Errorf("an agent set the task to %s", status)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := boardIssue(t, f); got.Status != before.Status || len(got.Completions) != 0 {
		t.Fatalf("an agent changed the issue: %s %+v", got.Status, got.Completions)
	}
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, issues.PhaseStopped)
}

type bearerToken string

func (b bearerToken) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(clone)
}
