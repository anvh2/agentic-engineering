package sqlite

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	api "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var (
	byOwner = api.By{Name: documentapi.OwnerAuthor, Actor: models.ActorHuman}
	byLead  = api.By{Name: "lead", Actor: models.ActorRuntime}
)

func storedObjective(t *testing.T, db *Store, id int64) api.Objective {
	t.Helper()
	objective, err := db.Objective(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return objective
}

func objectiveOf(t *testing.T, db *Store, document int64) int64 {
	t.Helper()
	stored, err := db.Document(context.Background(), document, 0)
	if err != nil {
		t.Fatal(err)
	}
	return pointed(stored.ObjectiveID)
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

func approveNow(t *testing.T, db *Store, id int64) {
	t.Helper()
	if err := db.ApproveObjective(context.Background(), shown(storedObjective(t, db, id)), byOwner); err != nil {
		t.Fatal(err)
	}
}

func createIssue(t *testing.T, db *Store, project int64, title string) int64 {
	t.Helper()
	id, err := db.CreateIssue(context.Background(), newIssue(project, title))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func planIssue(db *Store, objective, issue int64, dependsOn ...int64) error {
	return db.PlanIssue(context.Background(), api.PlanIssue{ObjectiveID: objective, IssueID: issue, DependsOn: dependsOn, By: byLead})
}

func finishIssue(t *testing.T, db *Store, id int64) {
	t.Helper()
	stored, err := db.Issue(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CompleteIssueManually(context.Background(), id, stored.Version, "done in test"); err != nil {
		t.Fatal(err)
	}
}

// approvedObjective creates a plan with its own objective from conversation,
// approves it and plans one issue.
func approvedObjective(t *testing.T, db *Store, project, conversation int64, title string) (int64, int64) {
	t.Helper()
	id := objectiveOf(t, db, createDocument(t, db, project, models.DocumentTypePlan, title, "# "+title, conversation))
	approveNow(t, db, id)
	issue := createIssue(t, db, project, title+" issue")
	if err := planIssue(db, id, issue); err != nil {
		t.Fatal(err)
	}
	return id, issue
}

func writeReport(t *testing.T, db *Store, project, plan int64, verdict models.ReportVerdict) int64 {
	t.Helper()
	create := documentapi.Create{
		ProjectID: project,
		Type:      models.DocumentTypeReport,
		Title:     "Delivery",
		Content:   "# Delivery",
		Author:    lead,
		Report:    &documentapi.Report{PlanID: plan, Verdict: verdict},
	}
	id, err := db.CreateDocument(context.Background(), create, uuid.NewString(), uuid.NewString(), uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func eventKinds(objective api.Objective) []models.ObjectiveEventKind {
	var kinds []models.ObjectiveEventKind
	for _, event := range objective.Events {
		kinds = append(kinds, event.Kind)
	}
	return kinds
}

func TestAnObjectiveExistsBeforeAnyPlanIssueOrConversation(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep, web := seedProject(t, db, "AEP"), seedProject(t, db, "WEB")
	create := api.Create{
		ProjectID:   aep,
		Title:       "Session continuity",
		Description: "Why",
		Scope:       "In: resume",
		By:          byLead,
	}
	id, err := db.CreateObjective(ctx, create, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	create.ProjectID = web
	if _, err := db.CreateObjective(ctx, create, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	objective := storedObjective(t, db, id)
	if objective.Key != "AEP-OBJ-1" || objective.ProjectKey != "AEP" || objective.Stage != api.StageDraft || objective.Orchestration != models.OrchestrationIdle ||
		objective.Plan != "" || objective.Conversation.ID != 0 || !slices.Equal(eventKinds(objective), []models.ObjectiveEventKind{models.ObjectiveEventKindCreated}) {
		t.Fatalf("objective = %+v", objective)
	}
	listed, err := db.Objectives(ctx, api.Query{ProjectID: aep})
	if err != nil || len(listed) != 1 || listed[0].ID != id {
		t.Fatalf("listed = %+v, %v; another project's objective must not show", listed, err)
	}
	for _, ref := range []string{"aep-obj-1", "1", objective.UID} {
		if got, err := db.ObjectiveID(ctx, ref); err != nil || got != id {
			t.Errorf("ObjectiveID(%q) = %d, %v", ref, got, err)
		}
	}
	if err := db.ApproveObjective(ctx, shown(objective), byOwner); !errors.Is(err, store.ErrPlanMissing) {
		t.Fatalf("approving without a plan err = %v", err)
	}

	// A plan joins it, and a second one is refused.
	plan := documentapi.Create{
		ProjectID:   aep,
		Type:        models.DocumentTypePlan,
		Title:       "Plan",
		Content:     "# Plan",
		Author:      lead,
		ObjectiveID: id,
	}
	if _, err := db.CreateDocument(ctx, plan, uuid.NewString(), uuid.NewString(), uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateDocument(ctx, plan, uuid.NewString(), uuid.NewString(), uuid.NewString()); !errors.Is(err, store.ErrPlanExists) {
		t.Fatalf("a second plan err = %v", err)
	}
	if got := storedObjective(t, db, id); got.Plan != "AEP-PLAN-1" || len(got.Documents) != 1 {
		t.Fatalf("objective = %+v", got)
	}
}

func TestApprovalCoversExactlyWhatWasShown(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	plan := createDocument(t, db, project, models.DocumentTypePlan, "Plan", "v1", 0)
	id := objectiveOf(t, db, plan)

	seen := shown(storedObjective(t, db, id))
	if _, err := db.ReviseDocument(ctx, edit(plan, 1, "v2", lead, 0), uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if err := db.ApproveObjective(ctx, seen, byOwner); !errors.Is(err, store.ErrStale) {
		t.Fatalf("approving a revision that is no longer the latest err = %v", err)
	}
	seen = shown(storedObjective(t, db, id))
	design := createDocument(t, db, project, models.DocumentTypeDesign, "Design", "d1", 0)
	if err := db.AttachDocument(ctx, api.Attach{DocumentID: design, ObjectiveID: id, By: byLead}); err != nil {
		t.Fatal(err)
	}
	if err := db.ApproveObjective(ctx, seen, byOwner); !errors.Is(err, store.ErrStale) {
		t.Fatalf("approving without the document that joined err = %v", err)
	}
	if got := storedObjective(t, db, id); got.Approval != nil || got.Stage != api.StageDraft {
		t.Fatalf("a refused approval was recorded: %+v", got.Summary)
	}

	approveNow(t, db, id)
	approved := storedObjective(t, db, id)
	snapshot := approved.Approval.Metadata.Documents
	if approved.Stage != api.StageApproved || approved.Orchestration != models.OrchestrationRunning || approved.Approval.Author != documentapi.OwnerAuthor ||
		len(snapshot) != 2 || snapshot[0].Key != "AEP-PLAN-1" || snapshot[0].Revision != 2 || snapshot[0].ContentSHA256 != approved.Documents[0].ContentSHA256 {
		t.Fatalf("approved = %+v, snapshot %+v", approved.Summary, snapshot)
	}
	if stored, err := db.Document(ctx, plan, 0); err != nil || stored.ApprovedRevision != 2 {
		t.Fatalf("the plan's own approval = %d, %v", stored.ApprovedRevision, err)
	}
	for _, statement := range []string{`UPDATE objective_events SET author = 'x'`, `DELETE FROM objective_events`} {
		if _, err := db.db.ExecContext(ctx, statement); err == nil {
			t.Errorf("the database accepted: %s", statement)
		}
	}
}

func TestOnlyAMaterialChangeWaitsForANewApproval(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	plan := createDocument(t, db, project, models.DocumentTypePlan, "Plan", "v1", 0)
	id := objectiveOf(t, db, plan)
	approveNow(t, db, id)
	first, second := createIssue(t, db, project, "first"), createIssue(t, db, project, "second")

	minor := edit(plan, 1, "v1, spelled right", lead, 0)
	minor.Impact = models.ImpactMinor
	if _, err := db.ReviseDocument(ctx, minor, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if storedObjective(t, db, id).ChangePending {
		t.Fatal("a minor change waits for approval")
	}
	if err := planIssue(db, id, first); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReviseDocument(ctx, edit(plan, 2, "v3 adds scope", lead, 0), uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	hidden := edit(plan, 3, "v4 only a word", lead, 0)
	hidden.Impact = models.ImpactMinor
	if _, err := db.ReviseDocument(ctx, hidden, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if !storedObjective(t, db, id).ChangePending {
		t.Fatal("a later minor change hid a material one")
	}
	if err := planIssue(db, id, second); !errors.Is(err, store.ErrRevisionPending) {
		t.Fatalf("planning an issue while a change waits err = %v", err)
	}
	if err := planIssue(db, id, first); err != nil {
		t.Fatalf("an issue already planned keeps its place: %v", err)
	}

	// Approving a change does not resume what the Owner stopped.
	if err := db.SetOrchestration(ctx, id, 0, models.OrchestrationStopped, byOwner); err != nil {
		t.Fatal(err)
	}
	approveNow(t, db, id)
	if err := planIssue(db, id, second); err != nil {
		t.Fatal(err)
	}
	if got := storedObjective(t, db, id); got.Orchestration != models.OrchestrationStopped || got.ChangePending {
		t.Fatalf("after approving the change = %+v", got.Summary)
	}

	// A new scope is always material.
	scope := "Out: export"
	if err := db.UpdateObjective(ctx, api.Update{ObjectiveID: id, Scope: &scope, By: byLead}); err != nil {
		t.Fatal(err)
	}
	if !storedObjective(t, db, id).ChangePending {
		t.Fatal("a new scope needs no approval")
	}
}

func TestOrchestrationFollowsItsDeclaredTransitions(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	id := objectiveOf(t, db, createDocument(t, db, project, models.DocumentTypePlan, "Plan", "v1", 0))
	if err := db.SetOrchestration(ctx, id, 0, models.OrchestrationRunning, byOwner); !errors.Is(err, store.ErrStale) {
		t.Fatalf("running a draft err = %v", err)
	}
	approveNow(t, db, id)
	stale := storedObjective(t, db, id).Version - 1
	if err := db.SetOrchestration(ctx, id, stale, models.OrchestrationPaused, byLead); !errors.Is(err, store.ErrStale) {
		t.Fatalf("pausing with an old version err = %v", err)
	}
	for _, state := range []models.Orchestration{models.OrchestrationPaused, models.OrchestrationRunning, models.OrchestrationStopped} {
		if err := db.SetOrchestration(ctx, id, 0, state, byLead); err != nil {
			t.Fatalf("to %s: %v", state, err)
		}
	}
	if err := db.SetOrchestration(ctx, id, 0, models.OrchestrationPaused, byLead); !errors.Is(err, store.ErrStale) {
		t.Fatalf("pausing a stopped objective err = %v", err)
	}
	if running, err := db.RunningObjectives(ctx); err != nil || len(running) != 0 {
		t.Fatalf("running = %+v, %v", running, err)
	}
	if err := db.SetFollowUps(ctx, id, models.FollowUpsHeld, byOwner); err != nil {
		t.Fatal(err)
	}
	if err := db.SetFollowUps(ctx, id, models.FollowUpsOff, byOwner); err != nil {
		t.Fatal(err)
	}
	if err := db.SetFollowUps(ctx, id, models.FollowUpsHeld, byOwner); !errors.Is(err, store.ErrStale) {
		t.Fatalf("holding follow-ups that are off err = %v", err)
	}
}

func TestAReviewedDependencyReleasesOnlyOnceIntegrated(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	id, first := approvedObjective(t, db, project, 0, "Sessions")
	second := createIssue(t, db, project, "second")
	if err := planIssue(db, id, second, first); err != nil {
		t.Fatal(err)
	}
	other := objectiveOf(t, db, createDocument(t, db, project, models.DocumentTypePlan, "Other", "v1", 0))
	approveNow(t, db, other)
	third := createIssue(t, db, project, "third")
	if err := planIssue(db, other, third, first); err != nil {
		t.Fatal(err)
	}
	waiting := func() []string {
		t.Helper()
		state, _, err := db.IssueState(ctx, second)
		if err != nil {
			t.Fatal(err)
		}
		return state.Waiting
	}
	review := func(metadata string) {
		t.Helper()
		if _, err := db.db.ExecContext(ctx, `UPDATE executions SET metadata = ? WHERE issue_id = ?`, metadata, first); err != nil {
			t.Fatal(err)
		}
	}
	insertExecution(t, db, first, "IN_REVIEW")
	review(`{"request":{},"verdict":"APPROVED","approved_review":"rvw_1","repositories":[{"repository_id":1,"files":[{"path":"a.go"}],"snapshot_commit":"` + strings.Repeat("a", 40) + `"}]}`)
	if got := waiting(); !slices.Equal(got, []string{"AEP-1"}) {
		t.Fatalf("a review alone released the dependency: %v", got)
	}
	if got := storedObjective(t, db, id); got.Progress != (api.Progress{Total: 2, Reviewed: 1}) || got.Stage != api.StageInProgress {
		t.Fatalf("progress = %+v, %s", got.Progress, got.Stage)
	}
	integrated := func(snapshot string) string {
		return `{"request":{},"verdict":"APPROVED","approved_review":"rvw_1","repositories":[{"repository_id":1,"files":[{"path":"a.go"}],"snapshot_commit":"` + strings.Repeat("a", 40) +
			`","integration":{"snapshot_commit":"` + strings.Repeat(snapshot, 40) + `","branch":"main","commit":"` + strings.Repeat("c", 40) + `","checked_at":"2026-12-27T08:00:00Z"}}]}`
	}
	review(integrated("b"))
	if got := waiting(); !slices.Equal(got, []string{"AEP-1"}) {
		t.Fatalf("the integration of another snapshot released the dependency: %v", got)
	}
	review(integrated("a"))
	if got := waiting(); len(got) != 0 {
		t.Fatalf("still waits for %v", got)
	}
	if affected, err := db.AffectedObjectives(ctx, first); err != nil || !slices.Equal(affected, []int64{id, other}) {
		t.Fatalf("affected = %v, %v; want both objectives", affected, err)
	}
}

func TestAcceptanceNeedsEveryPlannedIssueAndTheReportShown(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	plan := createDocument(t, db, project, models.DocumentTypePlan, "Plan", "v1", 0)
	id := objectiveOf(t, db, plan)
	approveNow(t, db, id)
	issue := createIssue(t, db, project, "planned")
	if err := planIssue(db, id, issue); err != nil {
		t.Fatal(err)
	}
	grouped := createIssue(t, db, project, "grouped only")
	if err := db.GroupIssue(ctx, api.Group{IssueID: grouped, ObjectiveID: id, By: byOwner}); err != nil {
		t.Fatal(err)
	}
	if got := storedObjective(t, db, id).Blockers; len(got) != 2 {
		t.Fatalf("blockers = %q", got)
	}
	report := writeReport(t, db, project, plan, models.VerdictNotReady)
	accept := func(revision int64) error {
		return db.AcceptObjective(ctx, id, api.DocumentRevision{DocumentID: report, Revision: revision}, nil, byOwner)
	}
	if err := accept(1); !errors.Is(err, store.ErrStale) {
		t.Fatalf("accepting with an unfinished issue err = %v", err)
	}
	finishIssue(t, db, issue)
	if got := storedObjective(t, db, id); got.Stage != api.StageDeliveryReview || got.Ready || len(got.Blockers) != 1 || !strings.Contains(got.Blockers[0], "AEP-REPORT-1") {
		t.Fatalf("with a report that is not ready = %s %q", got.Stage, got.Blockers)
	}
	revision := documentapi.Update{
		DocumentID: report,
		Base:       1,
		Title:      "Delivery",
		Content:    "# Ready",
		Author:     lead,
		Report:     &documentapi.Report{PlanID: plan, Verdict: models.VerdictReady},
	}
	if _, err := db.ReviseDocument(ctx, revision, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if got := storedObjective(t, db, id); !got.Ready || len(got.Blockers) != 0 {
		t.Fatalf("ready = %t, blockers = %q", got.Ready, got.Blockers)
	}
	if err := accept(1); !errors.Is(err, store.ErrStale) {
		t.Fatalf("accepting an older report err = %v", err)
	}
	for range 2 {
		if err := accept(2); err != nil {
			t.Fatal(err)
		}
	}
	accepted := storedObjective(t, db, id)
	kinds := eventKinds(accepted)
	if accepted.Stage != api.StageAccepted || accepted.Ready || accepted.Orchestration != models.OrchestrationIdle || accepted.Acceptance.Metadata.Report.Revision != 2 ||
		kinds[len(kinds)-1] != models.ObjectiveEventKindAccepted || kinds[len(kinds)-2] == models.ObjectiveEventKindAccepted {
		t.Fatalf("accepted = %+v, events %v", accepted.Summary, kinds)
	}
}
