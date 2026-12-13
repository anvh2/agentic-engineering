package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
)

func TestGlobalDocumentsAndTheSelectedSourceAreStoredApart(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(ctx, filepath.Join(t.TempDir(), "knowledge.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.SaveGlobalKnowledge(ctx, knowledgemodel.KindDocument, map[string]string{"Guide": "text"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveGlobalKnowledge(ctx, knowledgemodel.KindDraft, map[string]string{"Idea": "draft"}); err != nil {
		t.Fatal(err)
	}
	if docs, err := store.GlobalKnowledge(ctx, knowledgemodel.KindDocument); err != nil || len(docs) != 1 || docs["Guide"] != "text" {
		t.Fatalf("documents = %v, %v", docs, err)
	}
	if drafts, err := store.GlobalKnowledge(ctx, knowledgemodel.KindDraft); err != nil || len(drafts) != 1 || drafts["Idea"] != "draft" {
		t.Fatalf("drafts = %v, %v", drafts, err)
	}
	if err := store.DeleteGlobalKnowledge(ctx, knowledgemodel.KindDraft, "Idea"); err != nil {
		t.Fatal(err)
	}
	if drafts, _ := store.GlobalKnowledge(ctx, knowledgemodel.KindDraft); len(drafts) != 0 {
		t.Fatalf("a deleted draft is still stored: %v", drafts)
	}
	if source, err := store.KnowledgeSource(ctx); err != nil || source != (knowledgemodel.Source{}) {
		t.Fatalf("source before any selection = %+v, %v", source, err)
	}
	want := knowledgemodel.Source{Root: "/knowledge", Repository: "org/repo", Ref: "main", Manifest: "{}"}
	if err := store.SaveKnowledgeSource(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got, err := store.KnowledgeSource(ctx); err != nil || got.Root != want.Root || got.Repository != want.Repository || got.Ref != want.Ref || got.Manifest != want.Manifest {
		t.Fatalf("source = %+v, %v; want %+v", got, err, want)
	}
	if err := store.SaveKnowledgeSource(ctx, knowledgemodel.Source{Root: "/other"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.KnowledgeSource(ctx); got.Root != "/other" || got.Ref != "" {
		t.Fatalf("replaced source = %+v", got)
	}
	if _, err := store.db.ExecContext(ctx, `INSERT INTO knowledge_source(id, root) VALUES (2, '/second')`); err == nil {
		t.Fatal("a second selected source was accepted")
	}
}
