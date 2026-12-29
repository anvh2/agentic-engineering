package objective

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/go-logr/logr"
	"github.com/google/uuid"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	api "github.com/anvh2/agentic-engineering/app/api/objective"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

var (
	byOwner = api.By{Name: documentapi.OwnerAuthor, Actor: models.ActorHuman}
	byLead  = api.By{Name: "lead", Actor: models.ActorRuntime}
	reviewA = strings.Repeat("a", 40)
)

// fakeExecutions stands in for the issue workflow. It keeps its executions in
// the real store, so an objective reads them as it reads the workflow's.
type fakeExecutions struct {
	store *sqlite.Store

	mu       sync.Mutex
	keys     []string
	started  []int64
	stopped  []int64
	accepted []int64
	inBranch map[int64]bool
}

func (f *fakeExecutions) latest(ctx context.Context, issueID int64) (executionapi.Execution, error) {
	executions, err := f.store.IssueExecutions(ctx, issueID)
	if err != nil || len(executions) == 0 {
		return executionapi.Execution{}, err
	}
	row := executions[len(executions)-1]
	attempts, err := f.store.Attempts(ctx, row.ID)
	if err != nil {
		return executionapi.Execution{}, err
	}
	return executionapi.Execution{
		Execution:    row,
		Attempt:      attempts[len(attempts)-1].Number,
		Active:       row.Phase == models.ExecutionPhaseRunning,
		AttemptsLeft: 1,
	}, nil
}

func (f *fakeExecutions) Start(ctx context.Context, req executionapi.StartRequest) (executionapi.Execution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys = append(f.keys, req.Key)
	if _, err := f.store.AttemptByKey(ctx, req.Key); !errors.Is(err, store.ErrMissing) {
		current, latestErr := f.latest(ctx, req.IssueID)
		return current, errors.Join(err, latestErr)
	}
	current, err := f.latest(ctx, req.IssueID)
	if err != nil {
		return executionapi.Execution{}, err
	}
	f.started = append(f.started, req.IssueID)
	if current.ID == 0 {
		_, _, err = f.store.StartExecution(ctx, models.Execution{IssueID: req.IssueID, Phase: models.ExecutionPhaseRunning}, models.ExecutionAttempt{Number: 1, Key: &req.Key}, false)
	} else {
		current.Phase, current.Metadata.Cause = models.ExecutionPhaseRunning, ""
		_, _, err = f.store.SaveExecution(ctx, current.Execution, models.ExecutionAttempt{Number: current.Attempt + 1, Key: &req.Key})
	}
	if err != nil {
		return executionapi.Execution{}, err
	}
	return f.latest(ctx, req.IssueID)
}

func (f *fakeExecutions) Get(ctx context.Context, issueID int64) (executionapi.Execution, error) {
	return f.latest(ctx, issueID)
}

func (f *fakeExecutions) Stop(ctx context.Context, issueID int64) (executionapi.Execution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, issueID)
	return f.save(ctx, issueID, models.ExecutionPhaseStopped, func(metadata *models.ExecutionMetadata) { metadata.Cause = models.ExecutionCauseOwnerStop })
}

func (f *fakeExecutions) Accept(ctx context.Context, issueID int64, _ string) (executionapi.Execution, error) {
	if models.ActorFrom(ctx) != models.ActorHuman {
		return executionapi.Execution{}, erp.Forbidden
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accepted = append(f.accepted, issueID)
	return f.save(ctx, issueID, models.ExecutionPhaseAccepted, func(*models.ExecutionMetadata) {})
}

func (f *fakeExecutions) Integrate(ctx context.Context, issueID int64, _ string) ([]executionapi.IntegrationCheck, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.inBranch[issueID] {
		return []executionapi.IntegrationCheck{{Repository: "api", Branch: "main"}}, nil
	}
	_, err := f.save(ctx, issueID, models.ExecutionPhaseInReview, func(metadata *models.ExecutionMetadata) {
		snapshot := metadata.Repositories[0].SnapshotCommit
		metadata.Repositories[0].Integration = &models.RepositoryIntegration{SnapshotCommit: snapshot, Branch: "main", Commit: strings.Repeat("c", 40)}
	})
	return []executionapi.IntegrationCheck{{Repository: "api", Branch: "main", Integrated: true}}, err
}

// save moves the latest execution of an issue, as the workflow settles one.
func (f *fakeExecutions) save(ctx context.Context, issueID int64, phase models.ExecutionPhase, change func(*models.ExecutionMetadata)) (executionapi.Execution, error) {
	current, err := f.latest(ctx, issueID)
	if err != nil {
		return executionapi.Execution{}, err
	}
	current.Phase = phase
	change(&current.Metadata)
	if _, _, err := f.store.SaveExecution(ctx, current.Execution, models.ExecutionAttempt{Number: current.Attempt}); err != nil {
		return executionapi.Execution{}, err
	}
	return f.latest(ctx, issueID)
}

// settleMark is an issue no objective has; looking it up is how a test learns
// that the worker went round.
const settleMark = -1

type settlingStore struct {
	Store
	seen chan struct{}
}

func (s settlingStore) AffectedObjectives(ctx context.Context, issueID int64) ([]int64, error) {
	if issueID != settleMark {
		return s.Store.AffectedObjectives(ctx, issueID)
	}
	select {
	case s.seen <- struct{}{}:
	case <-ctx.Done():
	}
	return nil, nil
}

// emptyDatabase applies the migrations once; every test gets its own copy.
var emptyDatabase = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "objectives")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "empty.sqlite")
	db, err := sqlite.OpenStore(context.Background(), path, sqlite.DefaultConfig())
	if err != nil {
		return nil, err
	}
	if err := db.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

type fixture struct {
	t          *testing.T
	db         *sqlite.Store
	executions *fakeExecutions
	service    *Service
	seen       chan struct{}
	project    int64
	dev, rev   int64
	lead       int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	empty, err := emptyDatabase()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "objectives.sqlite")
	if err := os.WriteFile(path, empty, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.OpenStore(ctx, path, sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &fixture{t: t, db: db, executions: &fakeExecutions{store: db, inBranch: map[int64]bool{}}}
	project := models.Project{Name: "Antra", Key: "AEP", DeliveryPolicy: models.DeliveryPolicyKeepIsolated}
	if f.project, err = db.SaveProject(ctx, projectapi.Project{Project: project}); err != nil {
		t.Fatal(err)
	}
	f.dev, f.rev, f.lead = f.agent("emma", "Developer"), f.agent("rita", "Reviewer"), f.agent("alex", "Lead")
	f.open()
	return f
}

// open starts a service on the fixture's store, as an application start does.
func (f *fixture) open() {
	f.seen = make(chan struct{})
	f.service = New(context.Background(), Config{Store: settlingStore{Store: f.db, seen: f.seen}, Executions: f.executions, Log: logr.Discard()})
	f.t.Cleanup(f.service.Close)
	f.settle()
}

// settle waits until the worker finished everything asked of it so far. The
// first mark may share a round with that work; the second is in a later one.
func (f *fixture) settle() {
	for range 2 {
		f.service.IssueChanged(settleMark)
		<-f.seen
	}
}

func (f *fixture) agent(username, roleName string) int64 {
	f.t.Helper()
	ctx := context.Background()
	role, err := f.db.SaveRole(ctx, models.Role{Name: roleName, Instructions: "work", Status: models.RoleStatusActive})
	if err != nil {
		f.t.Fatal(err)
	}
	agent := models.Agent{
		Username: username,
		Name:     username,
		RoleID:   role,
		Status:   models.AgentStatusActive,
		Harness:  models.HarnessCodex,
	}
	id, err := f.db.SaveAgent(ctx, agent)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) issue(title string) int64 {
	f.t.Helper()
	issue := models.Issue{
		ProjectID:       f.project,
		Title:           title,
		Priority:        models.IssuePriorityMedium,
		Status:          models.IssueStatusTodo,
		WorkspacePolicy: models.WorkspacePolicyIsolated,
		CommitPolicy:    models.CommitPolicyNoCommits,
		AssigneeID:      &f.dev,
		ReviewerID:      &f.rev,
	}
	id, err := f.db.CreateIssue(context.Background(), issue)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) get(id int64) api.Objective {
	f.t.Helper()
	objective, err := f.service.Get(context.Background(), id)
	if err != nil {
		f.t.Fatal(err)
	}
	return objective
}

// document writes a document of the objective.
func (f *fixture) document(objective int64, kind models.DocumentType, report *documentapi.Report) int64 {
	f.t.Helper()
	create := documentapi.Create{
		ProjectID:   f.project,
		ObjectiveID: objective,
		Type:        kind,
		Title:       string(kind),
		Content:     "# " + string(kind),
		Author:      documentapi.Author{Name: "lead", Actor: models.ActorRuntime},
		Report:      report,
	}
	id, err := f.db.CreateDocument(context.Background(), create, uuid.NewString(), uuid.NewString(), uuid.NewString())
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

// draft creates an objective with a plan from conversation, if there is one.
func (f *fixture) draft(title string, conversation int64) api.Objective {
	f.t.Helper()
	by := byLead
	by.ConversationID = conversation
	created, err := f.service.Create(context.Background(), api.Create{ProjectID: f.project, Title: title, By: by})
	if err != nil {
		f.t.Fatal(err)
	}
	f.document(created.ID, models.DocumentTypePlan, nil)
	return f.get(created.ID)
}

// shown is the approval of everything the objective holds now.
func shown(objective api.Objective) api.Approve {
	approve := api.Approve{ObjectiveID: objective.ID, Version: objective.Version}
	for _, document := range objective.Documents {
		if api.Approvable(document.Type) {
			approve.Documents = append(approve.Documents, api.DocumentRevision{DocumentID: document.ID, Revision: document.Revision})
		}
	}
	return approve
}

func (f *fixture) approved(title string, conversation int64) api.Objective {
	f.t.Helper()
	objective, err := f.service.Approve(context.Background(), shown(f.draft(title, conversation)), byOwner)
	if err != nil {
		f.t.Fatal(err)
	}
	return objective
}

func (f *fixture) plan(objective, issue int64, dependsOn ...int64) {
	f.t.Helper()
	if err := f.service.PlanIssue(context.Background(), api.PlanIssue{ObjectiveID: objective, IssueID: issue, DependsOn: dependsOn, By: byLead}); err != nil {
		f.t.Fatal(err)
	}
}

// work settles the execution of an issue as phase and tells the service.
func (f *fixture) work(issue int64, phase models.ExecutionPhase, change func(*models.ExecutionMetadata)) {
	f.t.Helper()
	f.executions.mu.Lock()
	_, err := f.executions.save(context.Background(), issue, phase, change)
	f.executions.mu.Unlock()
	if err != nil {
		f.t.Fatal(err)
	}
	f.service.IssueChanged(issue)
	f.settle()
}

// review passes the independent review of an issue with one changed file.
func (f *fixture) review(issue int64) {
	f.t.Helper()
	f.work(issue, models.ExecutionPhaseInReview, func(metadata *models.ExecutionMetadata) {
		metadata.Verdict, metadata.ApprovedReview, metadata.ReviewRounds = models.ReviewVerdictApproved, "rvw_1", 2
		metadata.Repositories = []models.ExecutionRepository{{RepositoryID: 1, SnapshotCommit: reviewA, Files: []models.ExecutionFile{{Path: "a.go"}}}}
	})
}

func (f *fixture) integrated(issue int64) {
	f.t.Helper()
	f.executions.mu.Lock()
	f.executions.inBranch[issue] = true
	f.executions.mu.Unlock()
	f.service.IssueChanged(issue)
	f.settle()
}

// wantStarted compares every start so far, in any order.
func (f *fixture) wantStarted(want ...int64) {
	f.t.Helper()
	f.settle()
	f.executions.mu.Lock()
	defer f.executions.mu.Unlock()
	got := slices.Clone(f.executions.started)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		f.t.Fatalf("started issues %v, want %v", got, want)
	}
}

func TestAnObjectiveIsCreatedAndEditedWithoutLosingAConcurrentChange(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	created, err := f.service.Create(ctx, api.Create{ProjectID: f.project, Title: "  Retry  ", Scope: "client only", By: byLead})
	if err != nil {
		t.Fatal(err)
	}
	if created.Key != "AEP-OBJ-1" || created.Title != "Retry" || created.Stage != api.StageDraft || created.Orchestration != models.OrchestrationIdle || created.Author != "lead" {
		t.Fatalf("created = %+v", created.Summary)
	}
	title := "Retry calls"
	updated, err := f.service.Update(ctx, api.Update{ObjectiveID: created.ID, Version: created.Version, Title: &title, By: byLead})
	if err != nil || updated.Title != title || updated.Scope != "client only" {
		t.Fatalf("updated = %+v, %v", updated.Summary, err)
	}
	if _, err := f.service.Update(ctx, api.Update{ObjectiveID: created.ID, Version: created.Version, Title: &title, By: byLead}); !errors.Is(err, erp.Conflict) {
		t.Fatalf("a stale edit err = %v, want a conflict", err)
	}
	for _, ref := range []string{"aep-obj-1", created.UID, "1"} {
		if id, err := f.service.Resolve(ctx, ref); err != nil || id != created.ID {
			t.Errorf("Resolve(%s) = %d, %v", ref, id, err)
		}
	}
	if _, err := f.service.Resolve(ctx, "AEP-PLAN-1"); !errors.Is(err, erp.NotFound) {
		t.Errorf("a plan key resolved to an objective: %v", err)
	}
}

func TestInvalidObjectiveTextIsRefused(t *testing.T) {
	f := newFixture(t)
	for _, tt := range []struct {
		name   string
		create api.Create
	}{
		{name: "no project", create: api.Create{Title: "x"}},
		{name: "blank title", create: api.Create{ProjectID: f.project, Title: " "}},
		{name: "long title", create: api.Create{ProjectID: f.project, Title: strings.Repeat("x", documentapi.MaxTitleBytes+1)}},
		{name: "long scope", create: api.Create{ProjectID: f.project, Title: "x", Scope: strings.Repeat("x", api.MaxTextBytes+1)}},
		{name: "not UTF-8", create: api.Create{ProjectID: f.project, Title: "x\xff"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := f.service.Create(context.Background(), tt.create); !errors.Is(err, erp.InvalidArgument) {
				t.Fatalf("Create() error = %v, want an invalid argument", err)
			}
		})
	}
}

func TestOnlyTheOwnerMakesTheOwnersDecisions(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	conversation := f.conversation(f.lead)
	objective, other := f.approved("Retry", conversation), f.approved("Other", 0)
	issue := f.issue("schema")
	f.plan(objective.ID, issue)
	design := f.document(objective.ID, models.DocumentTypeDesign, nil)
	f.settle()
	before := f.get(objective.ID)
	for _, tt := range []struct {
		name string
		call func() error
		want error
	}{
		{name: "approve", want: erp.Forbidden, call: func() error { _, err := f.service.Approve(ctx, shown(before), byLead); return err }},
		{name: "accept", want: erp.Forbidden, call: func() error {
			_, err := f.service.Accept(ctx, api.Accept{ObjectiveID: objective.ID}, byLead)
			return err
		}},
		{name: "turn follow-ups off", want: erp.Forbidden, call: func() error {
			_, err := f.service.SetFollowUps(ctx, objective.ID, models.FollowUpsOff, byLead)
			return err
		}},
		{name: "move the conversation", want: erp.Forbidden, call: func() error {
			_, err := f.service.SetConversation(ctx, api.SetConversation{ObjectiveID: objective.ID, Version: before.Version, AgentID: f.lead, By: byLead})
			return err
		}},
		{name: "take a document from another objective", want: erp.Forbidden, call: func() error {
			return f.service.Attach(ctx, api.Attach{DocumentID: design, ObjectiveID: other.ID, Move: true, By: byLead})
		}},
		{name: "take an issue from another objective", want: erp.Conflict, call: func() error {
			return f.service.Group(ctx, api.Group{IssueID: issue, ObjectiveID: other.ID, By: byLead})
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); !errors.Is(err, tt.want) {
				t.Fatalf("an agent's call error = %v, want %v", err, tt.want)
			}
			if after := f.get(objective.ID); after.Version != before.Version || len(after.Events) != len(before.Events) {
				t.Fatalf("a refused call changed the objective: %+v", after.Summary)
			}
		})
	}
}

func TestApprovalCoversOnlyWhatWasShown(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	bare, err := f.service.Create(ctx, api.Create{ProjectID: f.project, Title: "No plan", By: byLead})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Approve(ctx, shown(bare), byOwner); !errors.Is(err, erp.Conflict) || !strings.Contains(err.Error(), "no plan") {
		t.Fatalf("approving without a plan err = %v", err)
	}
	draft := f.draft("Retry", 0)
	f.document(draft.ID, models.DocumentTypeDesign, nil)
	if _, err := f.service.Approve(ctx, shown(draft), byOwner); !errors.Is(err, erp.Conflict) {
		t.Fatalf("approving what a new design changed err = %v, want a conflict", err)
	}
	approved, err := f.service.Approve(ctx, shown(f.get(draft.ID)), byOwner)
	if err != nil {
		t.Fatal(err)
	}
	if approved.Stage != api.StageApproved || approved.Orchestration != models.OrchestrationRunning || len(approved.Approval.Metadata.Documents) != 2 {
		t.Fatalf("approved = %+v", approved.Summary)
	}
}

func TestAcceptanceAcceptsTheReviewedIssuesAndThenTheObjective(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	objective := f.approved("Retry", 0)
	first, second := f.issue("schema"), f.issue("api")
	f.plan(objective.ID, first)
	f.plan(objective.ID, second)
	f.settle()
	f.review(first)
	plan, _ := objective.PlanDocument()
	report := f.document(objective.ID, models.DocumentTypeReport, &documentapi.Report{PlanID: plan.ID, Verdict: models.VerdictReady})
	acceptance := func() api.Accept {
		current := f.get(objective.ID)
		accept := api.Accept{ObjectiveID: objective.ID, Report: api.DocumentRevision{DocumentID: report, Revision: 1}}
		for _, issue := range current.Issues {
			accept.Issues = append(accept.Issues, api.ShownIssue{IssueID: issue.ID, ExecutionID: issue.ExecutionID, Review: issue.Review})
		}
		return accept
	}
	if _, err := f.service.Accept(ctx, acceptance(), byOwner); !errors.Is(err, erp.Conflict) || !strings.Contains(err.Error(), "AEP-2") {
		t.Fatalf("accepting with an unfinished issue err = %v", err)
	}
	early := acceptance()
	f.review(second)
	if _, err := f.service.Accept(ctx, early, byOwner); !errors.Is(err, erp.Conflict) || len(f.executions.accepted) != 0 {
		t.Fatalf("accepting a review that was not shown: err = %v, accepted %v", err, f.executions.accepted)
	}
	stale := acceptance()
	stale.Report.Revision = 2
	if _, err := f.service.Accept(ctx, stale, byOwner); !errors.Is(err, erp.Conflict) {
		t.Fatalf("accepting another report revision err = %v", err)
	}
	accepted, err := f.service.Accept(ctx, acceptance(), byOwner)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Stage != api.StageAccepted || accepted.Orchestration != models.OrchestrationIdle || accepted.Progress.Done != 2 || len(accepted.Acceptance.Metadata.Issues) != 2 {
		t.Fatalf("accepted = %+v", accepted.Summary)
	}
	if _, err := f.service.Accept(ctx, acceptance(), byOwner); err != nil || !slices.Equal(f.executions.accepted, []int64{first, second}) {
		t.Fatalf("a repeated acceptance: err = %v, accepted %v", err, f.executions.accepted)
	}
	late := api.PlanIssue{ObjectiveID: objective.ID, IssueID: f.issue("late"), By: byLead}
	if err := f.service.PlanIssue(ctx, late); !errors.Is(err, erp.Conflict) {
		t.Fatalf("planning work under an accepted objective err = %v, want a conflict", err)
	}
}
