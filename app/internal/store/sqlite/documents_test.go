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
	create := api.Create{
		ProjectID:      project,
		Type:           kind,
		Title:          title,
		Content:        content,
		Author:         lead,
		ConversationID: conversation,
	}
	id, err := db.CreateDocument(context.Background(), create, uuid.NewString(), uuid.NewString(), uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// edit is an update of a document titled "Plan".
func edit(document, base int64, content string, author api.Author, conversation int64) api.Update {
	return api.Update{
		DocumentID:     document,
		Base:           base,
		Title:          "Plan",
		Content:        content,
		Author:         author,
		ConversationID: conversation,
	}
}

func agentConversation(t *testing.T, db *Store, project int64) (int64, int64) {
	t.Helper()
	agent := seedAgent(t, db, "lead")
	conversation, err := db.CreateConversation(context.Background(), models.Conversation{
		ProjectID: &project,
		RefID:     strconv.FormatInt(agent.ID, 10),
		Type:      models.ConversationTypeAgent,
		Metadata:  models.ConversationMetadata{Title: "Session continuity"},
	})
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
	id := createDocument(t, db, project, models.DocumentTypeDesign, "Plan", "v1", 0)

	if err := db.ApproveDocumentRevision(ctx, id, 1, api.OwnerAuthor); err != nil {
		t.Fatal(err)
	}
	if err := db.ApproveDocumentRevision(ctx, id, 1, api.OwnerAuthor); err != nil {
		t.Fatalf("approving again: %v", err)
	}
	number, err := db.ReviseDocument(ctx, edit(id, 1, "v2", api.Author{Name: api.OwnerAuthor, Actor: models.ActorHuman}, 0), uuid.NewString())
	if err != nil || number != 2 {
		t.Fatalf("revise = %d, %v", number, err)
	}
	again, err := db.ReviseDocument(ctx, edit(id, 1, "v2", lead, 0), uuid.NewString())
	if err != nil || again != 2 {
		t.Fatalf("resending the latest content = %d, %v; want 2 and no new revision", again, err)
	}
	if _, err := db.ReviseDocument(ctx, edit(id, 1, "v3 from an old copy", lead, 0), uuid.NewString()); !errors.Is(err, store.ErrStale) {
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
	if err != nil || approved.ApprovedRevision != 2 {
		t.Fatalf("after approving revision 2 = %+v, %v", approved, err)
	}
}

func TestAConversationKeepsEveryRevisionItWasShown(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	conversation, agent := agentConversation(t, db, project)
	id := createDocument(t, db, project, models.DocumentTypePlan, "Plan", "first", conversation)
	if _, err := db.ReviseDocument(ctx, edit(id, 1, "second", lead, conversation), uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReviseDocument(ctx, edit(id, 2, "second", lead, conversation), uuid.NewString()); err != nil {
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
	if c := document.Conversations[0]; c.Title != "Session continuity" || c.AgentName != "lead" || c.AgentHarness != string(models.HarnessCodex) {
		t.Fatalf("a conversation is named by its title and agent, not its id: %+v", c)
	}
}

func TestAnUntitledConversationIsNamedByItsFirstMessage(t *testing.T) {
	for prompt, want := range map[string]string{
		"":                          "",
		"  Plan   the\nsync  ":      "Plan the sync",
		strings.Repeat("word ", 20): "word word word word word word word word word word word word…",
	} {
		if got := conversationTitle(prompt); got != want {
			t.Errorf("conversationTitle(%q) = %q, want %q", prompt, got, want)
		}
	}
}
