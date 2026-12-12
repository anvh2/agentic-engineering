package knowledge

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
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
			entry: knowledgeapi.KnowledgeEntry{ID: "skill", Path: "skills/debugging/SKILL.md"},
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

func TestStableKnowledgeRefreshDoesNotFollowReplacedDocumentSymlink(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "knowledge")
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	doc := selectedKnowledge{
		entry: knowledgeapi.KnowledgeEntry{ID: "standard", Path: "standards/GO.md"},
		body:  []byte("first"),
	}
	if err := materializeKnowledgeAt(t.Context(), dir, []selectedKnowledge{doc}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, doc.entry.Path)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	doc.body = []byte("second")
	if err := materializeKnowledgeAt(t.Context(), dir, []selectedKnowledge{doc}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(outside); err != nil || string(got) != "outside" {
		t.Fatalf("outside document changed: %q, %v", got, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "second" {
		t.Fatalf("stable document was not refreshed: %q, %v", got, err)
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
