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

func TestTaskPhaseDiscoveryPreservesMandatoryAndLanguageStandards(t *testing.T) {
	pack := KnowledgePack{Groups: []KnowledgeGroup{{ID: "architecture"}}, Entries: []KnowledgeEntry{
		{ID: "dna", Load: "bootstrap", Kind: "engineering"},
		{ID: "security", Load: "bootstrap", Kind: "standards"},
		{ID: "go", Load: "on-demand", Kind: "standards", Languages: []string{"go"}},
		{ID: "ts", Load: "on-demand", Kind: "standards", Languages: []string{"typescript"}},
		{ID: "rust", Load: "on-demand", Kind: "standards", Languages: []string{"rust"}},
		{ID: "review", Load: "on-demand", Kind: "skills", Roles: []string{"reviewer"}, Capabilities: []string{"quality"}},
		{ID: "layout", Load: "on-demand", Kind: "guides", Group: "architecture", Capabilities: []string{"architecture"}},
	}}
	for _, phase := range []string{"implement", "review", "revise", "complete verification"} {
		got, err := selectKnowledge(pack, KnowledgeContextRequest{Role: "reviewer", Languages: []string{"go", "typescript"}, Task: "GET health endpoint", Phase: phase, AssignedGroups: []string{"architecture"}})
		if err != nil {
			t.Fatal(err)
		}
		ids := map[string]bool{}
		for _, e := range got {
			ids[e.ID] = true
		}
		if !ids["dna"] || !ids["security"] || !ids["go"] || !ids["ts"] || ids["rust"] || ids["layout"] {
			t.Fatalf("%s: %v", phase, ids)
		}
		if phase != "implement" && !ids["review"] {
			t.Fatalf("missing phase knowledge: %s", phase)
		}
	}
}
