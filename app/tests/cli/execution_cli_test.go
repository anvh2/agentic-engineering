package cli_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr/testr"
	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// TestALeadStartsStopsAndContinuesAnExecutionThroughTheCLI drives the real
// issue workflow (SQLite store, runtime, AgentMock harness) from the antra
// CLI: only the Lead may control it, a repeated key launches once, Stop
// reaches the running turn, and Continue reuses the stopped worktree.
func TestALeadStartsStopsAndContinuesAnExecutionThroughTheCLI(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	ctx := context.Background()
	roleID, err := f.DB.SaveRole(ctx, models.Role{Name: "Lead", Instructions: "Coordinate.", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	lead := models.Agent{Name: "Lead Agent", Username: "lead", RoleID: roleID, Status: models.AgentStatusActive,
		Harness: f.Assignee.Harness, Model: f.Assignee.Model}
	if lead.ID, err = f.DB.SaveAgent(ctx, lead); err != nil {
		t.Fatal(err)
	}

	dir, err := os.MkdirTemp("", "acli")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, cli.SocketName)
	grants := cli.NewGrants(socket)
	server, err := cli.Listen(socket, grants, cli.Sources{
		Records:       func() (cli.Records, error) { return f.DB, nil },
		Work:          func() (cli.Work, error) { return f.Work, nil },
		Comments:      func() (cli.Comments, error) { return f.Service, nil },
		Executions:    func() (cli.Executions, error) { return f.Service, nil },
		Conversations: func() (cli.Conversations, error) { return f.Conversations, nil },
		Notify:        (&notifications{}).notify,
	}, testr.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	clientFor := func(member models.Agent) *cli.Client {
		creds, revoke := grants.Issue(cli.Scope{AgentID: member.ID, AgentName: member.Username, ProjectID: f.Project, Label: "integration"}, time.Hour)
		t.Cleanup(revoke)
		return cli.NewClient(creds.Socket, creds.Token)
	}
	ref := issueKey(t, f)

	// A Developer cannot start its own issue, and nothing is launched.
	var refused *cli.Error
	if _, err := clientFor(f.Assignee).StartIssue(ctx, ref, cli.StartRequest{}); !errors.As(err, &refused) || refused.Code != cli.CodeForbidden {
		t.Fatalf("developer start = %v", err)
	}
	if view := f.View(t); view.ID != 0 || f.AssigneeAdapter().Calls() != 0 {
		t.Fatalf("a refused start launched: execution %d, calls %d", view.ID, f.AssigneeAdapter().Calls())
	}

	// The Lead starts; the first turn blocks until it is stopped.
	started := make(chan struct{})
	f.AssigneeAdapter().Queue(agentmock.Response{
		Result: agent.TurnResult{NativeSessionID: "native-dev-1"},
		Do: func(ctx context.Context, _ agent.TurnSpec) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	leadClient := clientFor(lead)
	key := uuid.NewString()
	first, err := leadClient.StartIssue(ctx, ref, cli.StartRequest{Key: key})
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := leadClient.StartIssue(ctx, ref, cli.StartRequest{Key: key})
	if err != nil || replayed.Execution.ID != first.Execution.ID {
		t.Fatalf("replayed start = %+v, %v; want execution %d", replayed.Execution, err, first.Execution.ID)
	}
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		t.Fatal("the developer turn never started")
	}
	running, err := clientFor(f.Reviewer).IssueExecution(ctx, ref)
	if err != nil || running.Execution.Phase != string(models.ExecutionPhaseRunning) || len(running.Execution.Repositories) == 0 {
		t.Fatalf("running view = %+v, %v", running.Execution, err)
	}
	worktree := running.Execution.Repositories[0].Dir

	// The Lead stops the running turn.
	if _, err := leadClient.StopIssue(ctx, ref); err != nil {
		t.Fatal(err)
	}
	stopped := f.Wait(t, models.ExecutionPhaseStopped)
	if f.AssigneeAdapter().Calls() != 1 {
		t.Fatalf("assignee calls after stop = %d, want 1 (no duplicate launch)", f.AssigneeAdapter().Calls())
	}

	// Continue goes on in the same worktree, as a new execution of the issue.
	continued, err := leadClient.StartIssue(ctx, ref, cli.StartRequest{Continue: true})
	if err != nil {
		t.Fatal(err)
	}
	if continued.Execution.ID == stopped.ID {
		t.Fatalf("continue reused execution %d", stopped.ID)
	}
	f.WaitIdle(t)
	after, err := leadClient.IssueExecution(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if after.Execution.ContinuedFrom != stopped.ID || len(after.Execution.Repositories) == 0 || after.Execution.Repositories[0].Dir != worktree {
		t.Fatalf("continued view = %+v, want continued from %d in %s", after.Execution, stopped.ID, worktree)
	}

	// The Lead reads what the agents handed over; a Developer may not.
	conversation, err := leadClient.IssueConversation(ctx, ref, 0, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	summaries := 0
	for _, m := range conversation.Messages {
		if m.Attempt == 2 && strings.HasPrefix(m.Body, "Execution summary, attempt 2.") {
			summaries++
		}
	}
	if len(conversation.Attempts) != 2 || summaries != 1 {
		t.Fatalf("conversation = %+v, want both attempts and the runtime summary of attempt 2", conversation)
	}
	if _, err := clientFor(f.Assignee).IssueConversation(ctx, ref, 0, 50, 0); !errors.As(err, &refused) || refused.Code != cli.CodeForbidden {
		t.Fatalf("developer conversation read = %v", err)
	}

	issue, err := f.DB.Issue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	var attributions []string
	for _, comment := range issue.Comments {
		if comment.Actor == models.ActorHuman {
			t.Fatalf("a CLI control was recorded as the Director: %q", comment.Content)
		}
		if strings.Contains(comment.Content, "by lead lead through the antra CLI") {
			attributions = append(attributions, comment.Content)
		}
	}
	if len(attributions) != 3 {
		t.Fatalf("attributions = %q, want start, stop and continue once each", attributions)
	}
	f.CheckInvariants(t)
}

func issueKey(t *testing.T, f *execfixture.Fixture) string {
	t.Helper()
	issue, err := f.DB.Issue(context.Background(), f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	return issue.Key
}
