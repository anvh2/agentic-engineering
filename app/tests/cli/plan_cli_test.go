package cli_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-logr/logr/testr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/document"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// planRig is the part of the composition root a plan needs: the document
// service over the fixture's store and workflow, the antra CLI in front of
// both, and the issue notifications relayed to the orchestration.
type planRig struct {
	f      *execfixture.Fixture
	relay  atomic.Pointer[func(int64)]
	docs   document.Service
	server *cli.Server
	grants *cli.Grants
}

func (r *planRig) notify(id int64) {
	if consume := r.relay.Load(); consume != nil {
		(*consume)(id)
	}
}

// open starts the document service and the CLI, as the application does on
// launch.
func (r *planRig) open(t *testing.T) {
	t.Helper()
	f := r.f
	r.docs = document.New(document.Config{
		Store:      f.DB,
		Executions: func() document.Executions { return f.Service },
		Log:        testr.New(t),
	})
	consume := r.docs.IssueChanged
	r.relay.Store(&consume)
	dir, err := os.MkdirTemp("", "aplan")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, cli.SocketName)
	r.grants = cli.NewGrants(socket)
	docs := r.docs
	r.server, err = cli.Listen(socket, r.grants, cli.Sources{
		Records:       func() (cli.Records, error) { return f.DB, nil },
		Work:          func() (cli.Work, error) { return f.Work, nil },
		Comments:      func() (cli.Comments, error) { return f.Service, nil },
		Executions:    func() (cli.Executions, error) { return f.Service, nil },
		Conversations: func() (cli.Conversations, error) { return f.Conversations, nil },
		Documents:     func() (cli.Documents, error) { return docs, nil },
		Notify:        r.notify,
	}, testr.New(t))
	if err != nil {
		t.Fatal(err)
	}
}

// close stops the CLI and the document service, as the application does on
// quit.
func (r *planRig) close(t *testing.T) {
	t.Helper()
	r.relay.Store(nil)
	if err := r.server.Close(context.Background()); err != nil {
		t.Error(err)
	}
	r.docs.Close()
}

func (r *planRig) client(t *testing.T, member models.Agent) *cli.Client {
	t.Helper()
	creds, revoke := r.grants.Issue(cli.Scope{AgentID: member.ID, ProjectID: r.f.Project, Label: "chat"}, time.Hour)
	t.Cleanup(revoke)
	return cli.NewClient(creds.Socket, creds.Token)
}

// gatedTurn holds an implementation turn until release is closed, after
// telling started that it runs.
func gatedTurn(started chan<- string, release <-chan struct{}) agentmock.Response {
	return agentmock.Response{
		Result: agent.TurnResult{FinalText: "Implemented."},
		Do: func(ctx context.Context, spec agent.TurnSpec) error {
			if err := execfixture.WriteFiles(spec, map[string]string{"0/hello.txt": "after\n"}); err != nil {
				return err
			}
			started <- spec.Prompt
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return nil
			}
		},
	}
}

// receive returns which of the titles the next started turn works on.
func receive(t *testing.T, started <-chan string, what string, titles ...string) string {
	t.Helper()
	select {
	case prompt := <-started:
		for _, title := range titles {
			if strings.Contains(prompt, title) {
				return title
			}
		}
		t.Fatalf("%s: the turn names none of %q: %s", what, titles, prompt)
	case <-time.After(30 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
	return ""
}

func executionsOf(t *testing.T, f *execfixture.Fixture, issueID int64) int {
	t.Helper()
	rows, err := f.DB.IssueExecutions(context.Background(), issueID)
	if err != nil {
		t.Fatal(err)
	}
	return len(rows)
}

// TestAnApprovedPlanRunsItsIssuesInOrderAcrossARestartUntilTheOwnerStopsIt
// drives a plan through the real store, issue workflow (AgentMock harness),
// document service and antra CLI: nothing runs before approval, independent
// issues run in parallel, a dependent issue waits for its dependencies to be
// accepted, a restart neither loses the plan nor launches twice, and the
// Owner's Stop stops the running execution for good.
func TestAnApprovedPlanRunsItsIssuesInOrderAcrossARestartUntilTheOwnerStopsIt(t *testing.T) {
	rig := &planRig{}
	f := execfixture.New(t, execfixture.Options{Notify: rig.notify})
	rig.f = f
	ctx := context.Background()
	roleID, err := f.DB.SaveRole(ctx, models.Role{Name: "Lead", Instructions: "Coordinate.", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	lead := models.Agent{Name: "Lead Agent", Username: "lead", RoleID: roleID, Status: models.AgentStatusActive, Harness: f.Assignee.Harness, Model: f.Assignee.Model}
	if lead.ID, err = f.DB.SaveAgent(ctx, lead); err != nil {
		t.Fatal(err)
	}
	rig.open(t)
	leadClient := rig.client(t, lead)

	// The Lead writes the plan; the Owner has not approved it.
	created, err := leadClient.CreateDocument(ctx, cli.DocumentWrite{Type: "plan", Title: "Greeting", Content: "# Greeting\n\n## Implementation Plan\n\n1. Schema\n2. API\n3. UI\n"})
	if err != nil {
		t.Fatal(err)
	}
	plan := created.Document
	if plan.Key != "FIX-PLAN-1" || plan.Revision != 1 || plan.ApprovedRevision != 0 {
		t.Fatalf("created = %+v", plan)
	}
	var refused *cli.Error
	if _, err := leadClient.CreateIssue(ctx, cli.CreateRequest{Title: "Schema", Plan: plan.Key}); !errors.As(err, &refused) || refused.Code != cli.CodeConflict {
		t.Fatalf("an issue from an unapproved plan = %v", err)
	}

	// The Owner approves revision 1; the Lead breaks it down and assigns.
	if _, err := rig.docs.Approve(ctx, plan.ID, 1); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan string, 4), make(chan struct{})
	for range 2 {
		f.AssigneeAdapter().Queue(gatedTurn(started, release))
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed(""), nil))
	}
	issue := func(title string, dependsOn ...string) int64 {
		result, err := leadClient.CreateIssue(ctx, cli.CreateRequest{Title: title, Plan: plan.Key, DependsOn: dependsOn})
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		return result.Issue.ID
	}
	const schemaTitle, apiTitle, uiTitle = "Greeting schema step", "Greeting API step", "Greeting UI step"
	schema, api := issue(schemaTitle), issue(apiTitle)
	ui := issue(uiTitle, issueKeyOf(t, f, schema), issueKeyOf(t, f, api))
	for _, id := range []int64{ui, schema, api} {
		key := issueKeyOf(t, f, id)
		if _, err := leadClient.AssignIssue(ctx, key, cli.AssignRequest{Assignee: f.Assignee.Username, Reviewer: f.Reviewer.Username}); err != nil {
			t.Fatalf("assign %s: %v", key, err)
		}
	}

	// Schema and API run at the same time; UI waits for both.
	running := map[string]bool{}
	running[receive(t, started, "the first issue", schemaTitle, apiTitle, uiTitle)] = true
	running[receive(t, started, "the second issue", schemaTitle, apiTitle, uiTitle)] = true
	if !running[schemaTitle] || !running[apiTitle] {
		t.Fatalf("running together = %v, want the schema and API steps", running)
	}
	close(release)
	f.WaitIssue(t, schema, models.ExecutionPhaseInReview)
	f.WaitIssue(t, api, models.ExecutionPhaseInReview)
	if view := f.ViewIssue(t, ui); view.ID != 0 {
		t.Fatalf("UI started before its dependencies were done: %+v", view)
	}
	if view := f.ViewIssue(t, f.IssueID); view.ID != 0 {
		t.Fatal("an issue outside the plan was started")
	}

	// The application restarts: the plan, its approval and its issues stay,
	// and nothing is launched twice.
	rig.close(t)
	f.Restart(t)
	rig.open(t)
	stored, err := rig.docs.Get(ctx, plan.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if stored.ApprovedRevision != 1 || stored.Revision != 1 || stored.Orchestration != models.OrchestrationRunning || len(stored.Issues) != 3 {
		t.Fatalf("after restart = %+v", stored.Summary.Document)
	}
	time.Sleep(200 * time.Millisecond)
	for _, id := range []int64{schema, api} {
		if n := executionsOf(t, f, id); n != 1 {
			t.Fatalf("issue %d has %d executions after the restart, want 1", id, n)
		}
	}
	if executionsOf(t, f, ui) != 0 {
		t.Fatal("UI started on restart before its dependencies were done")
	}

	// The Owner accepts both; UI starts on its own.
	hold := make(chan struct{})
	f.AssigneeAdapter().Queue(gatedTurn(started, hold))
	for _, id := range []int64{schema, api} {
		if _, err := f.Service.Accept(ctx, id, "Accepted."); err != nil {
			t.Fatalf("accept %d: %v", id, err)
		}
	}
	if title := receive(t, started, "UI to start after its dependencies", schemaTitle, apiTitle, uiTitle); title != uiTitle {
		t.Fatalf("started %q, want the UI step", title)
	}

	// The Owner stops the plan: the running execution stops and nothing
	// starts again, not even after another restart of the orchestration.
	if _, err := rig.docs.Orchestrate(ctx, plan.ID, models.OrchestrationStopped); err != nil {
		t.Fatal(err)
	}
	f.WaitIssue(t, ui, models.ExecutionPhaseStopped)
	close(hold)
	rig.close(t)
	rig.open(t)
	defer rig.close(t)
	time.Sleep(200 * time.Millisecond)
	if n := executionsOf(t, f, ui); n != 1 {
		t.Fatalf("UI has %d executions after Stop and a restart, want 1", n)
	}
	if view := f.ViewIssue(t, ui); view.Phase != models.ExecutionPhaseStopped {
		t.Fatalf("UI after Stop = %s", view.Phase)
	}
	f.CheckInvariants(t)
}

func issueKeyOf(t *testing.T, f *execfixture.Fixture, id int64) string {
	t.Helper()
	issue, err := f.DB.Issue(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return issue.Key
}
