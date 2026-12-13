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
	if _, err := store.db.ExecContext(ctx, `INSERT INTO knowledge(type, name, content) VALUES ('SOURCE', 'second', '{}')`); err == nil {
		t.Fatal("a second selected source was accepted")
	}
}

// The three tables of the knowledge and team modules that held a document, a
// source and a role's skill choices carry over into one knowledge table and one
// column of the role.
func TestUpgradeFoldsDocumentsAndTheSourceIntoOneTable(t *testing.T) {
	db := upgradeFrom(t, 52,
		`INSERT INTO global_knowledge(kind, name, content) VALUES ('DOCUMENT', 'Guide', 'text'), ('DRAFT', 'Idea', 'draft')`,
		`INSERT INTO knowledge_source(id, root, repository, ref, manifest) VALUES (1, '/knowledge', 'org/repo', 'main', 'manifest.json')`,
		`INSERT INTO roles(name, instructions) VALUES ('Developer', 'build'), ('Reviewer', 'review')`,
		`INSERT INTO role_skill_preferences(role_name, harness, skill_name) VALUES
			('Developer', 'CLAUDE', 'zeta'), ('Developer', 'CLAUDE', 'alpha'), ('Developer', 'CODEX', 'beta')`)
	for query, want := range map[string]string{
		`SELECT group_concat(type || ':' || name, ',') FROM (SELECT type, name FROM knowledge ORDER BY type)`:                 "DOCUMENT:Guide,DRAFT:Idea,SOURCE:selected",
		`SELECT content FROM knowledge WHERE type = 'SOURCE'`:                                                                 `{"root":"/knowledge","repository":"org/repo","ref":"main","manifest":"manifest.json"}`,
		`SELECT skill_exclusions FROM roles WHERE name = 'Developer'`:                                                         `{"CLAUDE":["alpha","zeta"],"CODEX":["beta"]}`,
		`SELECT skill_exclusions FROM roles WHERE name = 'Reviewer'`:                                                          `{}`,
		`SELECT count(*) FROM sqlite_master WHERE name IN ('global_knowledge', 'knowledge_source', 'role_skill_preferences')`: "0",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                                       "0",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, want %q (%v)", query, got, want, err)
		}
	}
}
