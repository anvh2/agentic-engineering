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

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/document"
	"github.com/anvh2/agentic-engineering/app/internal/service/memory"
	"github.com/anvh2/agentic-engineering/app/internal/service/objective"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

var byOwner = objectiveapi.By{Name: documentapi.OwnerAuthor, Actor: models.ActorHuman}

// objectiveRig is the part of the composition root an objective needs: the
// objective and document services over the fixture's store and workflow, the
// antra CLI in front of them, and the issue notifications relayed to the
// orchestration.
type objectiveRig struct {
	f          *execfixture.Fixture
	relay      atomic.Pointer[func(int64)]
	objectives *objective.Service
	server     *cli.Server
	grants     *cli.Grants
	member     models.Agent
	confirm    cli.Confirm
}

func (r *objectiveRig) notify(id int64) {
	if consume := r.relay.Load(); consume != nil {
		(*consume)(id)
	}
}

// open starts the services and the CLI, as the application does on launch.
func (r *objectiveRig) open(t *testing.T) {
	t.Helper()
	f := r.f
	docs := document.New(document.Config{
		Store:        f.DB,
		CommitExists: func(context.Context, string, string) (bool, error) { return true, nil },
		Log:          testr.New(t),
	})
	r.objectives = objective.New(context.Background(), objective.Config{Store: f.DB, Executions: f.Service, Log: testr.New(t)})
	consume := r.objectives.IssueChanged
	r.relay.Store(&consume)
	dir, err := os.MkdirTemp("", "aplan")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, cli.SocketName)
	r.grants = cli.NewGrants(socket)
	objectives := r.objectives
	r.server, err = cli.Listen(socket, r.grants, cli.Sources{
		Records:       func() (cli.Records, error) { return f.DB, nil },
		Work:          func() (cli.Work, error) { return f.Work, nil },
		Comments:      func() (cli.Comments, error) { return f.Service, nil },
		Executions:    func() (cli.Executions, error) { return f.Service, nil },
		Conversations: func() (cli.Conversations, error) { return f.Conversations, nil },
		Documents:     func() (cli.Documents, error) { return docs, nil },
		Memory:        func() (cli.Memory, error) { return memory.New(f.DB, testr.New(t)), nil },
		Objectives:    func() (cli.Objectives, error) { return objectives, nil },
		Confirm: func(ctx context.Context, scope cli.Scope, title, message string) (collaborationapi.Confirmation, error) {
			return r.confirm(ctx, scope, title, message)
		},
		Notify: r.notify,
	}, testr.New(t))
	if err != nil {
		t.Fatal(err)
	}
}

// close stops the CLI and the orchestration, as the application does on quit.
func (r *objectiveRig) close(t *testing.T) {
	t.Helper()
	r.relay.Store(nil)
	if err := r.server.Close(context.Background()); err != nil {
		t.Error(err)
	}
	r.objectives.Close()
}

// lead returns the CLI client of the Lead, whom the first call hires.
func (r *objectiveRig) lead(t *testing.T) *cli.Client {
	t.Helper()
	if r.member.ID != 0 {
		return r.client(t, r.member)
	}
	ctx := context.Background()
	roleID, err := r.f.DB.SaveRole(ctx, models.Role{Name: "Lead", Instructions: "Coordinate.", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	r.member = models.Agent{
		Name:     "Lead Agent",
		Username: "lead",
		RoleID:   roleID,
		Status:   models.AgentStatusActive,
		Harness:  r.f.Assignee.Harness,
		Model:    r.f.Assignee.Model,
	}
	if r.member.ID, err = r.f.DB.SaveAgent(ctx, r.member); err != nil {
		t.Fatal(err)
	}
	return r.client(t, r.member)
}

// plannedIssue has the Lead create and assign an issue of the objective.
func (r *objectiveRig) plannedIssue(t *testing.T, lead *cli.Client, objective, title string, dependsOn ...string) int64 {
	t.Helper()
	ctx := context.Background()
	created, err := lead.CreateIssue(ctx, cli.CreateRequest{Title: title, Objective: objective, DependsOn: dependsOn})
	if err != nil {
		t.Fatalf("create %s: %v", title, err)
	}
	if _, err := lead.AssignIssue(ctx, created.Issue.Key, cli.AssignRequest{Assignee: r.f.Assignee.Username, Reviewer: r.f.Reviewer.Username}); err != nil {
		t.Fatalf("assign %s: %v", created.Issue.Key, err)
	}
	return created.Issue.ID
}

func (r *objectiveRig) client(t *testing.T, member models.Agent) *cli.Client {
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

// TestAnApprovedObjectiveRunsItsIssuesInOrderAcrossARestartUntilTheOwnerStopsIt
// drives an objective through the real store, issue workflow (AgentMock
// harness), objective service and antra CLI: nothing runs before approval,
// independent issues run in parallel, a dependent issue waits for its
// dependencies, a restart neither loses the objective nor launches twice, and
// the Owner's Stop stops the running execution for good.
func TestAnApprovedObjectiveRunsItsIssuesInOrderAcrossARestartUntilTheOwnerStopsIt(t *testing.T) {
	rig := &objectiveRig{}
	f := execfixture.New(t, execfixture.Options{Notify: rig.notify})
	rig.f = f
	ctx := context.Background()
	rig.open(t)
	leadClient := rig.lead(t)

	// The Lead creates the objective and its plan; the Owner has not approved.
	created, err := leadClient.CreateObjective(ctx, cli.ObjectiveCreate{Title: "Greeting", Scope: "The greeting only."})
	if err != nil {
		t.Fatal(err)
	}
	ref := created.Objective.Key
	written, err := leadClient.CreateDocument(ctx, cli.DocumentWrite{Type: "plan", Objective: ref, Title: "Greeting", Content: "# Greeting\n\n1. Schema\n2. API\n3. UI\n"})
	if err != nil {
		t.Fatal(err)
	}
	if ref != "FIX-OBJ-1" || created.Objective.Stage != string(objectiveapi.StageDraft) || written.Document.Key != "FIX-PLAN-1" {
		t.Fatalf("created = %+v, %+v", created.Objective, written.Document)
	}
	draft, err := leadClient.CreateIssue(ctx, cli.CreateRequest{Title: "Drafted", Objective: ref})
	if err != nil {
		t.Fatal(err)
	}
	var refused *cli.Error
	if _, err := leadClient.LinkObjectiveIssue(ctx, ref, draft.Issue.Key, nil); !errors.As(err, &refused) || refused.Code != cli.CodeConflict {
		t.Fatalf("planning an issue before the approval = %v", err)
	}

	// The Owner approves what was shown; the Lead breaks it down and assigns.
	shown, err := rig.objectives.Get(ctx, created.Objective.ID)
	if err != nil {
		t.Fatal(err)
	}
	approve := objectiveapi.Approve{ObjectiveID: shown.ID, Version: shown.Version, Documents: []objectiveapi.DocumentRevision{{DocumentID: written.Document.ID, Revision: 1}}}
	if _, err := rig.objectives.Approve(ctx, approve, byOwner); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan string, 4), make(chan struct{})
	for range 2 {
		f.AssigneeAdapter().Queue(gatedTurn(started, release))
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed(""), nil))
	}
	issue := func(title string, dependsOn ...string) int64 {
		result, err := leadClient.CreateIssue(ctx, cli.CreateRequest{Title: title, Objective: ref, DependsOn: dependsOn})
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
	for _, id := range []int64{f.IssueID, draft.Issue.ID} {
		if view := f.ViewIssue(t, id); view.ID != 0 {
			t.Fatalf("issue %d is not planned work and was started", id)
		}
	}

	// The application restarts: the objective, its approval and its issues stay,
	// and nothing is launched twice.
	rig.close(t)
	f.Restart(t)
	rig.open(t)
	stored, err := rig.objectives.Get(ctx, shown.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Approval == nil || stored.Orchestration != models.OrchestrationRunning || stored.Progress.Total != 3 || stored.Progress.Reviewed != 2 || len(stored.Issues) != 4 {
		t.Fatalf("after restart = %+v", stored.Summary)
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

	// The Owner stops the objective: the running execution stops and nothing
	// starts again, not even after another restart of the orchestration.
	if _, err := rig.objectives.Orchestrate(ctx, shown.ID, models.OrchestrationStopped, byOwner); err != nil {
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

// TestAnObjectiveGoesOnByItselfAfterInterruptionsAndIntegration drives the
// parts nobody should have to push: a restart resumes the interrupted work in
// its session, a provider limit waits without a retry or a Lead turn, and a
// reviewed change releases its dependent once Antra finds it in the branch.
func TestAnObjectiveGoesOnByItselfAfterInterruptionsAndIntegration(t *testing.T) {
	rig := &objectiveRig{}
	f := execfixture.New(t, execfixture.Options{Notify: rig.notify})
	rig.f = f
	ctx := context.Background()
	rig.open(t)
	lead := rig.lead(t)
	const schemaTitle, apiTitle, docsTitle = "Greeting schema step", "Greeting API step", "Greeting docs step"
	created, err := lead.CreateObjective(ctx, cli.ObjectiveCreate{Title: "Greeting"})
	if err != nil {
		t.Fatal(err)
	}
	ref := created.Objective.Key
	plan, err := lead.CreateDocument(ctx, cli.DocumentWrite{Type: "plan", Objective: ref, Title: "Greeting", Content: "# Greeting\n"})
	if err != nil {
		t.Fatal(err)
	}
	shown, err := rig.objectives.Get(ctx, created.Objective.ID)
	if err != nil {
		t.Fatal(err)
	}
	approve := objectiveapi.Approve{ObjectiveID: shown.ID, Version: shown.Version, Documents: []objectiveapi.DocumentRevision{{DocumentID: plan.Document.ID, Revision: 1}}}
	if _, err := rig.objectives.Approve(ctx, approve, byOwner); err != nil {
		t.Fatal(err)
	}

	// The application restarts in the middle of a turn.
	started, never, release := make(chan string, 4), make(chan struct{}), make(chan struct{})
	f.AssigneeAdapter().Queue(gatedTurn(started, never))
	schema := rig.plannedIssue(t, lead, ref, schemaTitle)
	receive(t, started, "the schema step", schemaTitle)
	before := f.ViewIssue(t, schema)
	rig.close(t)
	f.Restart(t)
	f.AssigneeAdapter().Queue(gatedTurn(started, release))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed(""), nil))
	rig.open(t)
	defer rig.close(t)
	lead = rig.lead(t)
	// The session already holds the issue, so the turn names what it found.
	receive(t, started, "the interrupted step to go on", "retry in existing worktrees")
	close(release)
	reviewed := f.WaitIssue(t, schema, models.ExecutionPhaseInReview)
	if reviewed.ID != before.ID || reviewed.Attempt != 2 || len(reviewed.Metadata.UncountedAttemptNumbers) != 1 {
		t.Fatalf("resumed execution %d attempt %d, uncounted %v; want execution %d", reviewed.ID, reviewed.Attempt, reviewed.Metadata.UncountedAttemptNumbers, before.ID)
	}

	// A provider refuses the next issue: Antra waits, and asks nobody.
	limited := agentmock.Response{
		Result: agent.TurnResult{NativeError: "Claude turn failed: 5-hour limit reached \u2219 resets 11pm", ExitCode: 1},
		Do: func(_ context.Context, spec agent.TurnSpec) error {
			started <- spec.Prompt
			return nil
		},
	}
	f.AssigneeAdapter().Queue(limited)
	docs := rig.plannedIssue(t, lead, ref, docsTitle)
	receive(t, started, "the docs step", docsTitle)
	if refused := f.WaitIssue(t, docs, models.ExecutionPhaseFailed); refused.Metadata.Cause != models.ExecutionCauseProviderLimit {
		t.Fatalf("cause = %q", refused.Metadata.Cause)
	}

	// The dependent waits for the integration, not for the Owner.
	hold := make(chan struct{})
	defer close(hold)
	f.AssigneeAdapter().Queue(gatedTurn(started, hold))
	schemaKey := issueKeyOf(t, f, schema)
	api := rig.plannedIssue(t, lead, ref, apiTitle, schemaKey)
	if found, err := lead.IntegrateIssue(ctx, schemaKey, cli.IntegrateRequest{}); err != nil || found.Integrated {
		t.Fatalf("before the merge: %+v, %v", found, err)
	}
	if executionsOf(t, f, api) != 0 {
		t.Fatal("the dependent started on the review alone")
	}
	execfixture.Git(t, f.Repos[0], "merge", "--squash", reviewed.Metadata.Repositories[0].SnapshotCommit)
	execfixture.Git(t, f.Repos[0], "-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "-m", "Integrate the schema step")
	if found, err := lead.IntegrateIssue(ctx, schemaKey, cli.IntegrateRequest{}); err != nil || !found.Integrated {
		t.Fatalf("after the merge: %+v, %v", found, err)
	}
	receive(t, started, "the dependent to start", apiTitle)

	status, err := rig.objectives.Get(ctx, shown.ID)
	if err != nil {
		t.Fatal(err)
	}
	if status.Progress.Integrated != 1 || status.Progress.Done != 0 || executionsOf(t, f, docs) != 1 || f.ViewIssue(t, docs).Attempt != 1 {
		t.Fatalf("objective = %+v; the refused issue is at attempt %d", status.Progress, f.ViewIssue(t, docs).Attempt)
	}
}

func issueKeyOf(t *testing.T, f *execfixture.Fixture, id int64) string {
	t.Helper()
	issue, err := f.DB.Issue(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return issue.Key
}
