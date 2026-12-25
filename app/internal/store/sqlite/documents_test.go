package sqlite

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var lead = api.Author{Name: "lead", Actor: models.ActorRuntime}

func createDocument(t *testing.T, db *Store, project int64, kind models.DocumentType, title, content string, conversation int64) int64 {
	t.Helper()
	id, err := db.CreateDocument(context.Background(), api.Create{ProjectID: project, Type: kind, Title: title, Content: content, Author: lead, ConversationID: conversation}, uuid.NewString(), uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func agentConversation(t *testing.T, db *Store, project int64) (int64, int64) {
	t.Helper()
	agent := seedAgent(t, db, "lead")
	conversation, err := db.CreateConversation(context.Background(), models.Conversation{ProjectID: &project, RefID: strconv.FormatInt(agent.ID, 10), Type: models.ConversationTypeAgent})
	if err != nil {
		t.Fatal(err)
	}
	return conversation.ID, agent.ID
}

func TestDocumentsGetPerProjectAndTypeKeysAndStayInTheirProject(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep, web := seedProject(t, db, "AEP"), seedProject(t, db, "WEB")
	first := createDocument(t, db, aep, models.DocumentTypePlan, "Session continuity", "# Session continuity\n\nResume native sessions.", 0)
	createDocument(t, db, aep, models.DocumentTypePlan, "Second plan", "body", 0)
	createDocument(t, db, aep, models.DocumentTypeDecision, "Use SQLite", "We keep SQLite.", 0)
	createDocument(t, db, web, models.DocumentTypePlan, "Web plan", "session continuity for web", 0)

	document, err := db.Document(ctx, first, 0)
	if err != nil {
		t.Fatal(err)
	}
	if document.Key != "AEP-PLAN-1" || document.ProjectKey != "AEP" || document.Revision != 1 || document.Shown.Number != 1 || document.Sync != api.SyncLocal {
		t.Fatalf("document = %+v", document)
	}
	if _, err := uuid.Parse(document.UID); err != nil {
		t.Fatalf("uid %q is not a UUID", document.UID)
	}
	all, err := db.Documents(ctx, api.Query{ProjectID: aep})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, summary := range all {
		keys = append(keys, summary.Key)
		if summary.ProjectID != aep {
			t.Fatalf("listed %s of project %d", summary.Key, summary.ProjectID)
		}
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"AEP-DECISION-1", "AEP-PLAN-1", "AEP-PLAN-2"}) {
		t.Fatalf("keys = %v", keys)
	}
	found, err := db.Documents(ctx, api.Query{ProjectID: aep, Text: "SESSION native"})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].Key != "AEP-PLAN-1" || !strings.Contains(found[0].Snippet, "Session") {
		t.Fatalf("search = %+v", found)
	}
	plans, err := db.Documents(ctx, api.Query{ProjectID: aep, Type: models.DocumentTypeDecision})
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || plans[0].Key != "AEP-DECISION-1" {
		t.Fatalf("type filter = %+v", plans)
	}
	for _, ref := range []string{"aep-plan-1", strconv.FormatInt(first, 10), document.UID} {
		if id, err := db.DocumentID(ctx, ref); err != nil || id != first {
			t.Fatalf("DocumentID(%q) = %d, %v", ref, id, err)
		}
	}
	if _, err := db.DocumentID(ctx, "AEP-PLAN-9"); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("missing key err = %v", err)
	}
}

func TestDocumentRevisionsAreAppendOnlyAndAnApprovedOneNeverChanges(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	id := createDocument(t, db, project, models.DocumentTypePlan, "Plan", "v1", 0)

	if err := db.ApproveDocumentRevision(ctx, id, 1, api.OwnerAuthor); err != nil {
		t.Fatal(err)
	}
	if err := db.ApproveDocumentRevision(ctx, id, 1, api.OwnerAuthor); err != nil {
		t.Fatalf("approving again: %v", err)
	}
	number, err := db.ReviseDocument(ctx, api.Update{DocumentID: id, Base: 1, Title: "Plan", Content: "v2", Author: api.Author{Name: api.OwnerAuthor, Actor: models.ActorHuman}}, uuid.NewString())
	if err != nil || number != 2 {
		t.Fatalf("revise = %d, %v", number, err)
	}
	again, err := db.ReviseDocument(ctx, api.Update{DocumentID: id, Base: 1, Title: "Plan", Content: "v2", Author: lead}, uuid.NewString())
	if err != nil || again != 2 {
		t.Fatalf("resending the latest content = %d, %v; want 2 and no new revision", again, err)
	}
	if _, err := db.ReviseDocument(ctx, api.Update{DocumentID: id, Base: 1, Title: "Plan", Content: "v3 from an old copy", Author: lead}, uuid.NewString()); !errors.Is(err, store.ErrStale) {
		t.Fatalf("an edit of an old revision err = %v, want ErrStale", err)
	}
	if err := db.ApproveDocumentRevision(ctx, id, 1, api.OwnerAuthor); err != nil {
		t.Fatalf("an approved revision stays approved: %v", err)
	}
	if err := db.ApproveDocumentRevision(ctx, id, 3, api.OwnerAuthor); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("approving a missing revision err = %v", err)
	}

	document, err := db.Document(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	if document.Revision != 2 || document.ApprovedRevision != 1 || document.Shown.Content != "v1" || document.Shown.ApprovedAt == nil || len(document.Revisions) != 2 {
		t.Fatalf("document at revision 1 = %+v", document)
	}
	if document.Revisions[0].Number != 2 || document.Revisions[0].Base != 1 || document.Revisions[0].Author != api.OwnerAuthor || document.Revisions[0].Actor != models.ActorHuman {
		t.Fatalf("latest revision = %+v", document.Revisions[0])
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE document_revisions SET content = 'changed' WHERE document_id = ? AND number = 1`, id); err == nil {
		t.Fatal("the database let an approved revision's content change")
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE document_revisions SET content = 'changed' WHERE document_id = ? AND number = 2`, id); err == nil {
		t.Fatal("the database let a revision's content change")
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE document_revisions SET approved_by = 'someone' WHERE document_id = ? AND number = 1`, id); err == nil {
		t.Fatal("the database let an approval change")
	}
	if _, err := db.db.ExecContext(ctx, `DELETE FROM document_revisions WHERE document_id = ?`, id); err == nil {
		t.Fatal("the database let a revision be deleted")
	}
	if err := db.ApproveDocumentRevision(ctx, id, 2, api.OwnerAuthor); err != nil {
		t.Fatal(err)
	}
	approved, err := db.Document(ctx, id, 0)
	if err != nil || approved.ApprovedRevision != 2 || approved.Orchestration != models.OrchestrationRunning {
		t.Fatalf("after approving revision 2 = %+v, %v", approved, err)
	}
}

func TestPlanIssueLinksNeedAnApprovedRevisionAndStayInTheProject(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep, web := seedProject(t, db, "AEP"), seedProject(t, db, "WEB")
	plan := createDocument(t, db, aep, models.DocumentTypePlan, "Plan", "v1", 0)
	first, err := db.CreateIssue(ctx, newIssue(aep, "first"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := db.CreateIssue(ctx, newIssue(aep, "second"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateIssue(ctx, newIssue(web, "other"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.LinkIssue(ctx, api.IssueLink{DocumentID: plan, IssueID: first}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("linking to an unapproved plan err = %v, want ErrStale", err)
	}
	if err := db.ApproveDocumentRevision(ctx, plan, 1, api.OwnerAuthor); err != nil {
		t.Fatal(err)
	}
	if err := db.LinkIssue(ctx, api.IssueLink{DocumentID: plan, IssueID: other}); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("linking another project's issue err = %v, want ErrMissing", err)
	}
	if err := db.LinkIssue(ctx, api.IssueLink{DocumentID: plan, IssueID: first}); err != nil {
		t.Fatal(err)
	}
	if err := db.LinkIssue(ctx, api.IssueLink{DocumentID: plan, IssueID: second, DependsOn: []int64{first, first}}); err != nil {
		t.Fatal(err)
	}
	if err := db.LinkIssue(ctx, api.IssueLink{DocumentID: plan, IssueID: second, DependsOn: []int64{first}}); err != nil {
		t.Fatalf("relinking the same issue: %v", err)
	}
	another := createDocument(t, db, aep, models.DocumentTypePlan, "Another", "x", 0)
	if err := db.ApproveDocumentRevision(ctx, another, 1, api.OwnerAuthor); err != nil {
		t.Fatal(err)
	}
	if err := db.LinkIssue(ctx, api.IssueLink{DocumentID: another, IssueID: first}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("moving an issue to a second plan err = %v, want ErrStale", err)
	}
	document, err := db.Document(ctx, plan, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Issues) != 2 || document.Issues[1].Key != "AEP-2" || !slices.Equal(document.Issues[1].DependsOn, []string{"AEP-1"}) || document.Issues[1].Revision != 1 {
		t.Fatalf("plan issues = %+v", document.Issues)
	}
	found, link, ok, err := db.IssuePlan(ctx, second)
	if err != nil || !ok || found.ID != plan || !slices.Equal(link.DependsOn, []int64{first}) {
		t.Fatalf("IssuePlan = %+v %+v %t %v", found, link, ok, err)
	}
	if _, _, ok, err := db.IssuePlan(ctx, other); ok || err != nil {
		t.Fatalf("an issue outside every plan = %t, %v", ok, err)
	}
	running, err := db.RunningPlans(ctx)
	if err != nil || len(running) != 2 {
		t.Fatalf("running plans = %+v, %v", running, err)
	}
	if err := db.SetOrchestration(ctx, plan, models.OrchestrationStopped); err != nil {
		t.Fatal(err)
	}
	if running, _ := db.RunningPlans(ctx); len(running) != 1 || running[0].ID != another {
		t.Fatalf("running after a stop = %+v", running)
	}
	draft := createDocument(t, db, aep, models.DocumentTypePlan, "Draft", "x", 0)
	if err := db.SetOrchestration(ctx, draft, models.OrchestrationRunning); !errors.Is(err, store.ErrStale) {
		t.Fatalf("running an unapproved plan err = %v", err)
	}
}

func TestANewRevisionHoldsNewPlanIssuesUntilItIsApproved(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep := seedProject(t, db, "AEP")
	plan := createDocument(t, db, aep, models.DocumentTypePlan, "Plan", "v1", 0)
	if err := db.ApproveDocumentRevision(ctx, plan, 1, api.OwnerAuthor); err != nil {
		t.Fatal(err)
	}
	done, err := db.CreateIssue(ctx, newIssue(aep, "done"))
	if err != nil {
		t.Fatal(err)
	}
	added, err := db.CreateIssue(ctx, newIssue(aep, "added"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.LinkIssue(ctx, api.IssueLink{DocumentID: plan, IssueID: done}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReviseDocument(ctx, api.Update{DocumentID: plan, Base: 1, Title: "Plan", Content: "v2 adds scope", Author: lead}, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if err := db.LinkIssue(ctx, api.IssueLink{DocumentID: plan, IssueID: added}); !errors.Is(err, store.ErrRevisionPending) {
		t.Fatalf("a new issue while revision 2 awaits approval err = %v, want ErrRevisionPending", err)
	}
	if err := db.LinkIssue(ctx, api.IssueLink{DocumentID: plan, IssueID: done}); err != nil {
		t.Fatalf("an issue already in the plan keeps its link: %v", err)
	}
	if err := db.SetOrchestration(ctx, plan, models.OrchestrationStopped); err != nil {
		t.Fatal(err)
	}
	if err := db.ApproveDocumentRevision(ctx, plan, 2, api.OwnerAuthor); err != nil {
		t.Fatal(err)
	}
	if err := db.LinkIssue(ctx, api.IssueLink{DocumentID: plan, IssueID: added}); err != nil {
		t.Fatal(err)
	}
	if running, _ := db.RunningPlans(ctx); len(running) != 0 {
		t.Fatalf("approving a revision resumed a plan the Owner stopped: %+v", running)
	}
	document, err := db.Document(ctx, plan, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Issues) != 2 || document.Issues[0].Revision != 1 || document.Issues[1].Revision != 2 {
		t.Fatalf("each issue keeps the revision it was created from: %+v", document.Issues)
	}
}

func TestAConversationKeepsEveryRevisionItWasShown(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	conversation, agent := agentConversation(t, db, project)
	id := createDocument(t, db, project, models.DocumentTypePlan, "Plan", "first", conversation)
	if _, err := db.ReviseDocument(ctx, api.Update{DocumentID: id, Base: 1, Title: "Plan", Content: "second", Author: lead, ConversationID: conversation}, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReviseDocument(ctx, api.Update{DocumentID: id, Base: 2, Title: "Plan", Content: "second", Author: lead, ConversationID: conversation}, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	shown, err := db.ConversationDocuments(ctx, conversation)
	if err != nil {
		t.Fatal(err)
	}
	if len(shown) != 2 || shown[0].Shown.Number != 1 || shown[0].Shown.Content != "first" || shown[1].Shown.Number != 2 || shown[1].Revision != 2 || shown[1].Key != "AEP-PLAN-1" {
		t.Fatalf("shown = %+v", shown)
	}
	document, err := db.Document(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if document.ConversationID == nil || *document.ConversationID != conversation || len(document.Conversations) != 2 || document.Conversations[0].AgentID != agent || document.Conversations[0].ProjectID != project {
		t.Fatalf("document conversations = %+v origin %v", document.Conversations, document.ConversationID)
	}
}
