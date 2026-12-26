package document

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

var (
	agentAuthor = api.Author{Name: "lead", Actor: models.ActorRuntime}
	ownerAuthor = api.Author{Name: api.OwnerAuthor, Actor: models.ActorHuman}
)

// fakeExecutions stands in for the issue workflow: Start records a launch
// per idempotency key, as the workflow replays a repeated key.
type fakeExecutions struct {
	mu      sync.Mutex
	started map[int64]string
	keys    map[string]int
	stopped []int64
	active  map[int64]bool
	starts  chan int64
	// views replaces the execution an issue reads, for follow-up tests.
	views map[int64]executionapi.Execution
}

func newFakeExecutions() *fakeExecutions {
	return &fakeExecutions{started: map[int64]string{}, keys: map[string]int{}, active: map[int64]bool{}, starts: make(chan int64, 16)}
}

func (f *fakeExecutions) Start(_ context.Context, req executionapi.StartRequest) (executionapi.Execution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys[req.Key]++
	if _, ok := f.started[req.IssueID]; !ok {
		f.started[req.IssueID] = req.Key
		f.active[req.IssueID] = true
		f.starts <- req.IssueID
	}
	return executionapi.Execution{Execution: storedExecution(req.IssueID)}, nil
}

// storedExecution builds the stored part of an execution view.
func storedExecution(issueID int64) models.Execution {
	return models.Execution{ID: issueID * 10, IssueID: issueID}
}

func (f *fakeExecutions) Stop(_ context.Context, issueID int64) (executionapi.Execution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, issueID)
	f.active[issueID] = false
	return executionapi.Execution{Execution: storedExecution(issueID)}, nil
}

func (f *fakeExecutions) Get(_ context.Context, issueID int64) (executionapi.Execution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if view, ok := f.views[issueID]; ok {
		return view, nil
	}
	if _, ok := f.started[issueID]; !ok {
		return executionapi.Execution{}, nil
	}
	return executionapi.Execution{Execution: storedExecution(issueID), Active: f.active[issueID]}, nil
}

func (f *fakeExecutions) startedIssues() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ids []int64
	for id := range f.started {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

type fixture struct {
	t          *testing.T
	store      *sqlite.Store
	executions *fakeExecutions
	service    Service
	project    int64
	dev, rev   int64
	changed    chan int64
	// path is the database file, for states no operation produces any more.
	path string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "documents.sqlite")
	db, err := sqlite.OpenStore(ctx, path, sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &fixture{t: t, store: db, executions: newFakeExecutions(), changed: make(chan int64, 64), path: path}
	if f.project, err = db.SaveProject(ctx, projectapi.Project{Project: models.Project{Name: "Antra", Key: "AEP", DeliveryPolicy: models.DeliveryPolicyKeepIsolated}}); err != nil {
		t.Fatal(err)
	}
	role, err := db.SaveRole(ctx, models.Role{Name: "Developer", Instructions: "build", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range []struct {
		name string
		id   *int64
	}{{"emma", &f.dev}, {"rita", &f.rev}} {
		if *agent.id, err = db.SaveAgent(ctx, models.Agent{Username: agent.name, Name: agent.name, RoleID: role, Status: models.AgentStatusActive, Harness: models.HarnessCodex}); err != nil {
			t.Fatal(err)
		}
	}
	f.service = f.open()
	return f
}

// open starts a document service on the fixture's store, as an application
// start does.
func (f *fixture) open() Service {
	service := New(Config{Store: f.store, Executions: func() Executions { return f.executions }, Changed: func(id int64) { f.changed <- id }, Log: logr.Discard()})
	f.t.Cleanup(service.Close)
	return service
}

func (f *fixture) issue(title string, assigned bool) int64 {
	f.t.Helper()
	issue := models.Issue{ProjectID: f.project, Title: title, Priority: models.IssuePriorityMedium, Status: models.IssueStatusTodo,
		WorkspacePolicy: models.WorkspacePolicyIsolated, CommitPolicy: models.CommitPolicyNoCommits}
	if assigned {
		issue.AssigneeID, issue.ReviewerID = &f.dev, &f.rev
	}
	id, err := f.store.CreateIssue(context.Background(), issue)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) done(issueID int64) {
	f.t.Helper()
	issue, err := f.store.Issue(context.Background(), issueID)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.store.CompleteIssueManually(context.Background(), issueID, issue.Version, "done in test"); err != nil {
		f.t.Fatal(err)
	}
	f.service.IssueChanged(issueID)
}

func (f *fixture) plan(content string) api.Document {
	f.t.Helper()
	created, err := f.service.Create(context.Background(), api.Create{ProjectID: f.project, Type: models.DocumentTypePlan, Title: "Retry", Content: content, Author: agentAuthor})
	if err != nil {
		f.t.Fatal(err)
	}
	return created
}

func (f *fixture) awaitStart(want int64) {
	f.t.Helper()
	select {
	case got := <-f.executions.starts:
		if got != want {
			f.t.Fatalf("started issue %d, want %d", got, want)
		}
	case <-time.After(5 * time.Second):
		f.t.Fatalf("issue %d was not started", want)
	}
}

func (f *fixture) noStart() {
	f.t.Helper()
	select {
	case got := <-f.executions.starts:
		f.t.Fatalf("issue %d was started", got)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestDocumentEditsAddRevisionsAndAStaleEditIsAConflict(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	created := f.plan("# Retry\n\nv1")
	if created.Key != "AEP-PLAN-1" || created.Revision != 1 || created.Shown.Author != "lead" || created.Shown.Actor != models.ActorRuntime {
		t.Fatalf("created = %+v", created)
	}
	edited, err := f.service.Update(ctx, api.Update{DocumentID: created.ID, Base: 1, Content: "# Retry\n\nv2", Note: "Owner edit", Author: ownerAuthor})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Revision != 2 || edited.Title != "Retry" || edited.Shown.Note != "Owner edit" || len(edited.Revisions) != 2 {
		t.Fatalf("edited = %+v", edited)
	}
	_, err = f.service.Update(ctx, api.Update{DocumentID: created.ID, Base: 1, Content: "an edit of revision 1", Author: agentAuthor})
	if !errors.Is(err, erp.Conflict) {
		t.Fatalf("stale edit err = %v, want a conflict", err)
	}
	if _, err := f.service.Approve(ctx, created.ID, 1); !errors.Is(err, erp.Conflict) {
		t.Fatalf("approving a revision that is not the latest err = %v", err)
	}
	if _, err := f.service.Create(ctx, api.Create{ProjectID: f.project, Type: "ROADMAP", Title: "x", Author: agentAuthor}); !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("unknown type err = %v", err)
	}
	if _, err := f.service.Create(ctx, api.Create{ProjectID: f.project, Type: models.DocumentTypePlan, Title: " ", Author: agentAuthor}); !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("empty title err = %v", err)
	}
	if _, err := f.service.Get(ctx, 999, 0); !errors.Is(err, erp.NotFound) {
		t.Fatalf("missing document err = %v", err)
	}
}

func TestIssuesOutsideAPlanAreNotGated(t *testing.T) {
	f := newFixture(t)
	if err := f.service.MayStart(context.Background(), f.issue("loose", true)); err != nil {
		t.Fatalf("an issue outside every plan err = %v", err)
	}
}

func TestAStartAfterReviewPassesOnlyDependenciesWhoseReviewApprovedThem(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	plan := f.plan("# Retry")
	first, second, dependent := f.issue("schema", true), f.issue("api", true), f.issue("ui", true)
	if _, err := f.service.Approve(ctx, plan.ID, 1); err != nil {
		t.Fatal(err)
	}
	for _, link := range []api.IssueLink{{DocumentID: plan.ID, IssueID: first}, {DocumentID: plan.ID, IssueID: second}, {DocumentID: plan.ID, IssueID: dependent, DependsOn: []int64{first, second}}} {
		if err := f.service.LinkIssue(ctx, link); err != nil {
			t.Fatal(err)
		}
	}
	reviewed := map[int64]bool{first: true}
	check := func(_ context.Context, id int64) (bool, error) { return reviewed[id], nil }

	if _, err := f.service.MayStartAfterReview(ctx, dependent, check); !errors.Is(err, erp.Conflict) {
		t.Fatalf("one dependency not reviewed err = %v, want a conflict", err)
	}
	reviewed[second] = true
	relied, err := f.service.MayStartAfterReview(ctx, dependent, check)
	if err != nil || len(relied) != 2 {
		t.Fatalf("both reviewed: relied = %v, err = %v", relied, err)
	}
	if err := f.service.MayStart(ctx, dependent); !errors.Is(err, erp.Conflict) {
		t.Fatalf("a plain start must still wait for done dependencies, err = %v", err)
	}
	f.done(first)
	if relied, err := f.service.MayStartAfterReview(ctx, dependent, check); err != nil || len(relied) != 1 {
		t.Fatalf("a done dependency is not relied on: relied = %v, err = %v", relied, err)
	}
	if _, err := f.service.MayStartAfterReview(ctx, f.issue("loose", true), check); !errors.Is(err, erp.Conflict) {
		t.Fatalf("an issue outside every plan err = %v, want a conflict", err)
	}
	if _, err := f.service.MayStartAfterReview(ctx, dependent, nil); !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("no review state err = %v", err)
	}
	if _, err := f.service.Orchestrate(ctx, plan.ID, models.OrchestrationPaused); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.MayStartAfterReview(ctx, dependent, check); !errors.Is(err, erp.Conflict) {
		t.Fatalf("a paused plan err = %v, want a conflict", err)
	}
}
