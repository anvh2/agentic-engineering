package sqlite

import (
	"context"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestKnowledgeDraftsAndPublishedDocumentsAreStoredApart(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	if err := db.SaveKnowledge(ctx, models.KnowledgeStatusPublished, map[string]string{"Guide": "text"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveKnowledge(ctx, models.KnowledgeStatusDraft, map[string]string{"Guide": "draft", "Idea": "later"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveKnowledge(ctx, models.KnowledgeStatusPublished, map[string]string{"Guide": "edited"}); err != nil {
		t.Fatal(err)
	}
	published, err := db.Knowledge(ctx, models.KnowledgeStatusPublished)
	if err != nil || len(published) != 1 || published[0].Content != "edited" || !published[0].UpdatedAt.After(published[0].CreatedAt) {
		t.Fatalf("published = %+v, %v", published, err)
	}
	drafts, err := db.Knowledge(ctx, models.KnowledgeStatusDraft)
	if err != nil || len(drafts) != 2 || drafts[0].Name != "Guide" || drafts[1].Name != "Idea" {
		t.Fatalf("drafts = %+v, %v", drafts, err)
	}
	if err := db.DeleteKnowledge(ctx, models.KnowledgeStatusDraft, "Idea"); err != nil {
		t.Fatal(err)
	}
	if drafts, _ := db.Knowledge(ctx, models.KnowledgeStatusDraft); len(drafts) != 1 {
		t.Fatalf("drafts after delete = %+v", drafts)
	}
	if published, _ := db.Knowledge(ctx, models.KnowledgeStatusPublished); len(published) != 1 {
		t.Fatalf("a draft delete touched the published set: %+v", published)
	}
}

func TestSavingTheKnowledgeSourceSyncsRolesInOneTransaction(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	source := models.KnowledgeSource{Root: "/knowledge", Ref: "main"}
	from := api.RoleSource{ID: "src", Version: "1", Revision: "abc"}
	result, err := db.SaveKnowledgeSourceAndRoles(ctx, source, from, []api.RoleDefinition{
		{StableID: "dev", Name: "Developer", Instructions: "build", Checksum: "c1"},
		{StableID: "rev", Name: "Reviewer", Instructions: "review", Checksum: "c2"},
	})
	if err != nil || result.Added != 2 || len(result.Conflicts) != 0 {
		t.Fatalf("first sync = %+v, %v", result, err)
	}
	settings, err := db.Settings(ctx)
	if err != nil || settings.Metadata.KnowledgeSource == nil || *settings.Metadata.KnowledgeSource != source {
		t.Fatalf("settings = %+v, %v", settings, err)
	}
	roles, err := db.Roles(ctx)
	if err != nil || len(roles) != 2 || roles[0].Metadata.Import == nil || roles[0].Metadata.Import.Checksum != "c1" {
		t.Fatalf("roles = %+v, %v", roles, err)
	}
}
