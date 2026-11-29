package knowledge

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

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

func TestSafeRelativePathRejectsEscapesAndGitMetadata(t *testing.T) {
	for _, path := range []string{"", "/tmp/secret", "../secret", "docs/../../secret", ".git/config", ".git/objects/item", `docs\\policy.md`} {
		if _, err := safeKnowledgeRelativePath(path); err == nil {
			t.Errorf("accepted unsafe path %q", path)
		}
	}
	if got, err := safeKnowledgeRelativePath("guides/go/README.md"); err != nil || got != "guides/go/README.md" {
		t.Fatalf("valid relative path: %q, %v", got, err)
	}
}
