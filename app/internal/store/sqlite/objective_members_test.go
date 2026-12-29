package sqlite

import (
	"context"
	"errors"
	"slices"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestPlannedIssuesNeedAnApprovalAndStayInTheProject(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep, web := seedProject(t, db, "AEP"), seedProject(t, db, "WEB")
	plan := createDocument(t, db, aep, models.DocumentTypePlan, "Plan", "v1", 0)
	id := objectiveOf(t, db, plan)
	first, second, foreign := createIssue(t, db, aep, "first"), createIssue(t, db, aep, "second"), createIssue(t, db, web, "foreign")

	if err := planIssue(db, id, first); !errors.Is(err, store.ErrStale) {
		t.Fatalf("planning under a draft err = %v", err)
	}
	approveNow(t, db, id)
	if err := planIssue(db, id, foreign); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("planning another project's issue err = %v", err)
	}
	if err := planIssue(db, id, first, foreign); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("depending on another project's issue err = %v", err)
	}
	if err := planIssue(db, id, first); err != nil {
		t.Fatal(err)
	}
	if err := planIssue(db, id, second, first, first); err != nil {
		t.Fatal(err)
	}
	if err := planIssue(db, id, second, first); err != nil {
		t.Fatalf("planning the same issue again: %v", err)
	}
	another := objectiveOf(t, db, createDocument(t, db, aep, models.DocumentTypePlan, "Another", "x", 0))
	approveNow(t, db, another)
	if err := planIssue(db, another, first); !errors.Is(err, store.ErrStale) {
		t.Fatalf("planning an issue of another objective err = %v", err)
	}

	objective := storedObjective(t, db, id)
	if len(objective.Issues) != 2 || !objective.Issues[1].Planned || !slices.Equal(objective.Issues[1].DependsOn, []string{"AEP-1"}) || !slices.Equal(objective.Issues[1].Waiting, []string{"AEP-1"}) {
		t.Fatalf("issues = %+v", objective.Issues)
	}
	if edges, err := db.IssueDependencies(ctx, aep); err != nil || len(edges) != 1 || !slices.Equal(edges[second], []int64{first}) {
		t.Fatalf("dependencies = %v, %v", edges, err)
	}
	document, err := db.Document(ctx, plan, 0)
	if err != nil || len(document.Issues) != 2 || document.Issues[1].Key != "AEP-2" || document.Issues[1].Revision != 1 || !slices.Equal(document.Issues[1].DependsOn, []string{"AEP-1"}) {
		t.Fatalf("the plan's issues = %+v, %v", document.Issues, err)
	}
}

func TestGroupingAnIssueAuthorizesNothing(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep, web := seedProject(t, db, "AEP"), seedProject(t, db, "WEB")
	id, planned := approvedObjective(t, db, aep, 0, "Sessions")
	loose := createIssue(t, db, aep, "loose")
	group := func(issue, objective int64) error {
		return db.GroupIssue(ctx, api.Group{IssueID: issue, ObjectiveID: objective, By: byOwner})
	}
	if err := group(loose, id); err != nil {
		t.Fatal(err)
	}
	if state, _, err := db.IssueState(ctx, loose); err != nil || state.ObjectiveID != id || state.Planned {
		t.Fatalf("grouped issue = %+v, %v; it must not be planned", state, err)
	}
	if err := group(createIssue(t, db, web, "foreign"), id); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("grouping another project's issue err = %v", err)
	}
	insertExecution(t, db, planned, "RUNNING")
	if err := group(planned, 0); !errors.Is(err, store.ErrAgentBusy) {
		t.Fatalf("moving a running issue err = %v", err)
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE executions SET phase = 'STOPPED'`); err != nil {
		t.Fatal(err)
	}
	if err := group(planned, 0); err != nil {
		t.Fatal(err)
	}
	if state, _, err := db.IssueState(ctx, planned); err != nil || state.ObjectiveID != 0 || state.Planned {
		t.Fatalf("an issue that left keeps its authorization: %+v, %v", state, err)
	}
	kinds := eventKinds(storedObjective(t, db, id))
	if kinds[len(kinds)-1] != models.ObjectiveEventKindMemberRemoved || kinds[len(kinds)-2] != models.ObjectiveEventKindMemberAdded {
		t.Fatalf("events = %v", kinds)
	}

	// An issue can be created inside an objective; it is only grouped too.
	created := newIssue(aep, "created inside")
	created.ObjectiveID, created.ApprovalID = &id, new(int64)
	inside, err := db.CreateIssue(ctx, created)
	if err != nil {
		t.Fatal(err)
	}
	if state, _, err := db.IssueState(ctx, inside); err != nil || state.ObjectiveID != id || state.Planned {
		t.Fatalf("created inside = %+v, %v", state, err)
	}
}

func TestADocumentMovesOnlyWithTheOwnersMoveAndAPlanNever(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep, web := seedProject(t, db, "AEP"), seedProject(t, db, "WEB")
	plan := createDocument(t, db, aep, models.DocumentTypePlan, "One", "v1", 0)
	one := objectiveOf(t, db, plan)
	two := objectiveOf(t, db, createDocument(t, db, aep, models.DocumentTypePlan, "Two", "v1", 0))
	design := createDocument(t, db, aep, models.DocumentTypeDesign, "Design", "d", 0)
	foreign := createDocument(t, db, web, models.DocumentTypeDesign, "Foreign", "d", 0)
	attach := func(document, objective int64, move bool) error {
		return db.AttachDocument(ctx, api.Attach{DocumentID: document, ObjectiveID: objective, Move: move, By: byLead})
	}
	if err := attach(design, one, false); err != nil {
		t.Fatal(err)
	}
	if err := attach(design, two, false); !errors.Is(err, store.ErrStale) {
		t.Fatalf("taking a document without a move err = %v", err)
	}
	if err := attach(design, two, true); err != nil || objectiveOf(t, db, design) != two {
		t.Fatalf("moving a document: %v", err)
	}
	if err := attach(plan, two, true); !errors.Is(err, store.ErrStale) {
		t.Fatalf("moving a plan err = %v", err)
	}
	if err := attach(foreign, one, true); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("attaching another project's document err = %v", err)
	}
}
