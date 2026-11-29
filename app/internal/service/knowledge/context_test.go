package knowledge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeKnowledgeFixture(t *testing.T, entries []KnowledgeEntry, documents map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for i := range entries {
		if entries[i].Kind == "" {
			entries[i].Kind = "standards"
		}
		if entries[i].Status == "" {
			entries[i].Status = "approved"
		}
	}
	for path, content := range documents {
		file := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := KnowledgePack{
		SchemaVersion: 1,
		ID:            "fixture-knowledge",
		Version:       "1",
		Status:        "approved",
		Entries:       entries,
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "manifest.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return root
}
func TestBuildKnowledgeContextSelectsByRoleAndLanguage(t *testing.T) {
	entries := []KnowledgeEntry{
		{
			ID:     "dna",
			Path:   "knowledge/ENGINEERING.md",
			Kind:   "engineering",
			Load:   "bootstrap",
			Status: "draft",
		},
		{
			ID:    "developer",
			Path:  "knowledge/roles/developer/ROLE.md",
			Kind:  "roles",
			Load:  "bootstrap",
			Roles: []string{"developer"},
		},
		{
			ID:    "reviewer",
			Path:  "knowledge/roles/reviewer/ROLE.md",
			Kind:  "roles",
			Load:  "bootstrap",
			Roles: []string{"reviewer"},
		},
		{
			ID:        "go-standard",
			Path:      "knowledge/standards/go/STANDARD.md",
			Kind:      "standards",
			Load:      "bootstrap",
			Roles:     []string{"developer"},
			Languages: []string{"go"},
		},
		{
			ID:        "ts-standard",
			Path:      "knowledge/standards/typescript/STANDARD.md",
			Kind:      "standards",
			Load:      "bootstrap",
			Roles:     []string{"developer"},
			Languages: []string{"typescript"},
		},
		{
			ID:          "skill",
			Title:       "Debugging",
			Description: "Use when debugging",
			Path:        "knowledge/skills/debugging/SKILL.md",
			Kind:        "skills",
			Load:        "on-demand",
			Roles:       []string{"developer"},
		},
		{
			ID:    "reference",
			Path:  "knowledge/references/secret.md",
			Kind:  "references",
			Load:  "on-demand",
			Roles: []string{"reviewer"},
		},
	}
	docs := map[string]string{}
	for _, e := range entries {
		docs[e.Path] = "# " + e.ID
	}
	docs["knowledge/ENGINEERING.md"] = "---\ntitle: Core\n---\n# DNA"
	root := writeKnowledgeFixture(t, entries, docs)
	ctx, err := BuildKnowledgeContext(context.Background(), KnowledgeContextRequest{
		AgentID:   "emma",
		Root:      root,
		Role:      "Developer",
		Languages: []string{"go"},
		Assigned:  []string{"skill"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(ctx.Directory); err != nil {
			t.Errorf("remove knowledge fixture: %v", err)
		}
	})
	if len(ctx.Loaded) != 3 {
		t.Fatalf("bootstrap=%v", ctx.Loaded)
	}
	if !strings.Contains(ctx.Bootstrap, "# DNA") || strings.Contains(ctx.Bootstrap, "title: Core") {
		t.Errorf("frontmatter or body mismatch: %s", ctx.Bootstrap)
	}
	if strings.Contains(ctx.Bootstrap, "ts-standard") || strings.Contains(ctx.Bootstrap, "reviewer") || strings.Contains(ctx.Bootstrap, "# skill") {
		t.Errorf("overloaded bootstrap: %s", ctx.Bootstrap)
	}
	if len(ctx.Available) != 1 || ctx.Available[0] != "skill" {
		t.Fatalf("on demand=%v", ctx.Available)
	}
	if _, err := os.Stat(filepath.Join(ctx.Directory, "knowledge/skills/debugging/SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ctx.Directory, "knowledge/references/secret.md")); !os.IsNotExist(err) {
		t.Fatalf("unassigned document exposed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ctx.Directory, "knowledge/standards/typescript/STANDARD.md")); !os.IsNotExist(err) {
		t.Fatalf("irrelevant standard exposed: %v", err)
	}
	selected, available := 0, 0
	for _, e := range ctx.Events {
		if e.Kind == "knowledge.selected" {
			selected++
			if e.SHA256 == "" {
				t.Error("missing selected document hash")
			}
		}
		if e.Kind == "knowledge.available" {
			available++
		}
	}
	if selected != 3 || available != 1 {
		t.Fatalf("events=%+v", ctx.Events)
	}
}
func TestBuildKnowledgeContextRejectsInvalidAssignment(t *testing.T) {
	e := []KnowledgeEntry{{ID: "dna", Path: "dna.md", Load: "bootstrap"}, {ID: "review", Path: "review.md", Load: "on-demand", Roles: []string{"reviewer"}}}
	root := writeKnowledgeFixture(t, e, map[string]string{"dna.md": "Hello", "review.md": "Review"})
	_, err := BuildKnowledgeContext(context.Background(), KnowledgeContextRequest{Root: root, Role: "developer", Assigned: []string{"review"}})
	if err == nil {
		t.Fatal("expected rejection for foreign role")
	}
	_, err = BuildKnowledgeContext(context.Background(), KnowledgeContextRequest{Root: root, Role: "developer", Assigned: []string{"missing"}})
	if err == nil {
		t.Fatal("expected rejection for missing assignment")
	}
}
func TestBuildKnowledgeContextEnforcesBodyBudget(t *testing.T) {
	content := "---\ntitle: Test\n---\n" + strings.Repeat("x", knowledgeBootstrapLimit+1)
	root := writeKnowledgeFixture(t, []KnowledgeEntry{{ID: "dna", Path: "dna.md", Load: "bootstrap"}}, map[string]string{"dna.md": content})
	_, err := BuildKnowledgeContext(context.Background(), KnowledgeContextRequest{Root: root})
	if err == nil || !strings.Contains(err.Error(), "24 KB") {
		t.Fatalf("expected bootstrap limit error, got %v", err)
	}
}
func TestBuildKnowledgeContextVerifiesHash(t *testing.T) {
	root := writeKnowledgeFixture(t, []KnowledgeEntry{{ID: "dna", Path: "dna.md", Load: "bootstrap", SHA256: "0000"}}, map[string]string{"dna.md": "real"})
	_, err := BuildKnowledgeContext(context.Background(), KnowledgeContextRequest{Root: root})
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("expected checksum error, got %v", err)
	}
}
func TestKnowledgeRelativePath(t *testing.T) {
	for _, path := range []string{"../other.md", "/etc/passwd", ".git/config", "a" + string(rune(92)) + "b.md", ""} {
		if _, err := safeKnowledgeRelativePath(path); err == nil {
			t.Errorf("accepted unsafe path %q", path)
		}
	}
	got, err := safeKnowledgeRelativePath("knowledge/skills/debugging/SKILL.md")
	if err != nil || got != filepath.FromSlash("knowledge/skills/debugging/SKILL.md") {
		t.Fatalf("relative path=%q err=%v", got, err)
	}
}

func TestBuildKnowledgeContextCancelled(t *testing.T) {
	root := writeKnowledgeFixture(t, []KnowledgeEntry{
		{ID: "DNA", Path: "dna.md", Load: "bootstrap"},
	}, map[string]string{"dna.md": "content"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := BuildKnowledgeContext(ctx, KnowledgeContextRequest{Root: root})
	if err != context.Canceled {
		t.Fatalf("expected context canceled, got %v", err)
	}
}

func TestMaterializeKnowledgeKeepsScope(t *testing.T) {
	dir, err := materializeKnowledge(context.Background(), []selectedKnowledge{
		{
			entry: KnowledgeEntry{ID: "skill", Path: "skills/debugging/SKILL.md"},
			body:  []byte("# Debugging"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("remove console fixture: %v", err)
		}
	})
	path := filepath.Join(dir, "skills/debugging/SKILL.md")
	body, err := os.ReadFile(path)
	if err != nil || string(body) != "# Debugging" {
		t.Fatalf("materialized skill=%q err=%v", body, err)
	}
}
