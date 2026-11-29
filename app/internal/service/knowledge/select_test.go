package knowledge

import (
	"reflect"
	"strings"
	"testing"
)

func TestSelectKnowledgeAppliesLoadRoleAndLanguage(t *testing.T) {
	pack := KnowledgePack{
		Entries: []KnowledgeEntry{
			{
				ID:        "z-bootstrap",
				Load:      "bootstrap",
				Roles:     []string{"developer"},
				Languages: []string{"go"},
			},
			{
				ID:        "a-assigned",
				Load:      "on-demand",
				Roles:     []string{"developer"},
				Languages: []string{"go"},
			},
			{ID: "wrong-role", Load: "bootstrap", Roles: []string{"reviewer"}},
			{ID: "wrong-language", Load: "bootstrap", Languages: []string{"rust"}},
			{ID: "unassigned", Load: "on-demand"},
		},
	}
	got, err := selectKnowledge(pack, KnowledgeContextRequest{
		Role:      "Developer",
		Languages: []string{"Go"},
		Assigned:  []string{"a-assigned"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(got))
	for i, entry := range got {
		ids[i] = entry.ID
	}
	if want := []string{"a-assigned", "z-bootstrap"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("selected entries = %v, want %v", ids, want)
	}
}

func TestSelectKnowledgeRejectsInapplicableAssignment(t *testing.T) {
	pack := KnowledgePack{
		Entries: []KnowledgeEntry{{ID: "go-only", Load: "on-demand", Languages: []string{"go"}}},
	}
	_, err := selectKnowledge(pack, KnowledgeContextRequest{
		Role:      "developer",
		Languages: []string{"typescript"},
		Assigned:  []string{"go-only"},
	})
	if err == nil || !strings.Contains(err.Error(), "missing or not applicable") {
		t.Fatalf("expected inapplicable assignment error, got %v", err)
	}
}

func TestMarkdownBodyRemovesOnlyCompleteFrontMatter(t *testing.T) {
	got := string(knowledgeMarkdownBody([]byte("---\ntitle: Example\n---\n# Body\n")))
	if got != "# Body\n" {
		t.Fatalf("body = %q", got)
	}
	malformed := []byte("---\ntitle: Example\n")
	if got := knowledgeMarkdownBody(malformed); !reflect.DeepEqual(got, malformed) {
		t.Fatalf("malformed front matter changed: %q", got)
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
