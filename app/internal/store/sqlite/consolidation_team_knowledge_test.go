package sqlite

import (
	"context"
	"slices"
	"testing"
)

func TestRoleSkillExclusionsMigrateOntoTheRole(t *testing.T) {
	db := upgradeFrom(t, 43,
		`INSERT INTO roles(name, instructions) VALUES ('Developer', 'build'), ('Reviewer', 'review'), ('Empty', 'none')`,
		`INSERT INTO role_skill_preferences(role_name, harness, skill_name) VALUES
			('Developer', 'CLAUDE', 'zeta'), ('Developer', 'CLAUDE', 'alpha'), ('Developer', 'CODEX', 'beta'), ('Reviewer', 'CLAUDE', 'gamma')`)
	store := NewCoordination(db)
	ctx := context.Background()
	for _, tc := range []struct {
		role, harness string
		want          []string
	}{
		{"Developer", "CLAUDE", []string{"alpha", "zeta"}},
		{"Developer", "CODEX", []string{"beta"}},
		{"Reviewer", "CLAUDE", []string{"gamma"}},
		{"Reviewer", "CODEX", []string{}},
		{"Empty", "CLAUDE", []string{}},
	} {
		got, err := store.RoleSkillExclusions(ctx, tc.role, tc.harness)
		if err != nil || !slices.Equal(got, tc.want) || got == nil {
			t.Errorf("%s/%s = %v, %v; want %v", tc.role, tc.harness, got, err, tc.want)
		}
	}
	if err := store.SaveRoleSkillExclusions(ctx, "Developer", "CLAUDE", []string{"b", "a", "a"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.RoleSkillExclusions(ctx, "Developer", "CLAUDE"); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("replaced set = %v", got)
	}
	if got, _ := store.RoleSkillExclusions(ctx, "Developer", "CODEX"); !slices.Equal(got, []string{"beta"}) {
		t.Fatalf("other harness changed: %v", got)
	}
	if err := store.SaveRoleSkillExclusions(ctx, "Developer", "CLAUDE", nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.RoleSkillExclusions(ctx, "Developer", "CLAUDE"); len(got) != 0 {
		t.Fatalf("cleared set = %v", got)
	}
	if err := store.SaveRoleSkillExclusions(ctx, "Missing", "CLAUDE", []string{"x"}); err == nil {
		t.Fatal("saved exclusions for a missing role")
	}
}

func TestKnowledgeMigrationMergesDocumentsAndSource(t *testing.T) {
	db := upgradeFrom(t, 43,
		`INSERT INTO global_knowledge(kind, name, content) VALUES ('DOCUMENT', 'Guide', 'text'), ('DRAFT', 'Idea', 'draft')`,
		`INSERT INTO knowledge_source(id, root, repository, ref, manifest) VALUES (1, '/knowledge', 'org/repo', 'main', '{}')`)
	store := NewCoordination(db)
	ctx := context.Background()
	if docs, err := store.GlobalKnowledge(ctx, "DOCUMENT"); err != nil || len(docs) != 1 || docs["Guide"] != "text" {
		t.Fatalf("documents = %v, %v", docs, err)
	}
	if drafts, err := store.GlobalKnowledge(ctx, "DRAFT"); err != nil || drafts["Idea"] != "draft" {
		t.Fatalf("drafts = %v, %v", drafts, err)
	}
	source, err := store.KnowledgeSource(ctx)
	if err != nil || source["root"] != "/knowledge" || source["repository"] != "org/repo" || source["ref"] != "main" || source["manifest"] != "{}" {
		t.Fatalf("source = %v, %v", source, err)
	}
	if err := store.SaveKnowledgeSource(ctx, map[string]string{"root": "/other"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.KnowledgeSource(ctx); got["root"] != "/other" || got["ref"] != "" {
		t.Fatalf("replaced source = %v", got)
	}
	if _, err := db.Exec(`INSERT INTO knowledge(kind, name, content) VALUES ('SOURCE', 'second', '{}')`); err == nil {
		t.Fatal("a second SOURCE row was accepted")
	}
	if docs, _ := store.GlobalKnowledge(ctx, "SOURCE"); len(docs) != 1 {
		t.Fatalf("source rows = %v", docs)
	}
}
