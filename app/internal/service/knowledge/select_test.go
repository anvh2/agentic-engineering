package knowledge

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
)

func TestSelectKnowledgeAppliesLoadRoleAndLanguage(t *testing.T) {
	pack := knowledgeapi.KnowledgePack{
		Entries: []knowledgeapi.KnowledgeEntry{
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
	got, err := selectKnowledge(pack, knowledgeapi.KnowledgeContextRequest{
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

// This is the authoritative engineering-knowledge/main manifest at a804093.
// A normal implementation issue must not hide assigned testing or delivery
// standards merely because its prose omits their capability names.
func TestAssignedStandardsRemainDiscoverableWithAuthoritativeManifest(t *testing.T) {
	raw, err := os.ReadFile("testdata/engineering-knowledge-manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var pack knowledgeapi.KnowledgePack
	if err := json.Unmarshal(raw, &pack); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		role  string
		phase string
	}{
		{"implementation", "developer", "implement"},
		{"review", "reviewer", "review"},
		{"revision", "developer", "revise"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			contextRequest := knowledgeapi.KnowledgeContextRequest{
				Role:           tc.role,
				Languages:      []string{"go"},
				AssignedGroups: []string{"quality", "operations", "data"},
				Task:           "Update the issue report",
				Phase:          tc.phase,
			}
			selected, err := selectKnowledge(pack, contextRequest)
			if err != nil {
				t.Fatal(err)
			}
			ids := map[string]bool{}
			for _, entry := range selected {
				ids[entry.ID] = true
			}
			for _, id := range []string{"ENGINEERING.md", "standards.testing.STANDARD.md", "standards.delivery.STANDARD.md", "standards.database.STANDARD.md", "standards.go.STANDARD.md"} {
				if !ids[id] {
					t.Errorf("%s missing from selected discovery", id)
				}
			}
			if ids["guides.go-service.05-persistence.md"] || ids["guides.go-service.05b-transactions-migrations.md"] {
				t.Error("task-specific data guides were selected for an unrelated report")
			}
		})
	}
}

func TestSelectKnowledgeRejectsInapplicableAssignment(t *testing.T) {
	pack := knowledgeapi.KnowledgePack{
		Entries: []knowledgeapi.KnowledgeEntry{{ID: "go-only", Load: "on-demand", Languages: []string{"go"}}},
	}
	_, err := selectKnowledge(pack, knowledgeapi.KnowledgeContextRequest{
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
	pack := knowledgeapi.KnowledgePack{
		Groups: []knowledgeapi.KnowledgeGroup{{ID: "architecture"}},
		Entries: []knowledgeapi.KnowledgeEntry{
			{ID: "dna", Load: "bootstrap", Kind: "engineering"},
			{ID: "security", Load: "bootstrap", Kind: "standards"},
			{ID: "go", Load: "on-demand", Kind: "standards", Languages: []string{"go"}},
			{ID: "ts", Load: "on-demand", Kind: "standards", Languages: []string{"typescript"}},
			{ID: "rust", Load: "on-demand", Kind: "standards", Languages: []string{"rust"}},
			{
				ID:           "review",
				Load:         "on-demand",
				Kind:         "skills",
				Roles:        []string{"reviewer"},
				Capabilities: []string{"quality"},
			},
			{
				ID:           "layout",
				Load:         "on-demand",
				Kind:         "guides",
				Group:        "architecture",
				Capabilities: []string{"architecture"},
			},
		},
	}
	for _, phase := range []string{"implement", "review", "revise", "complete verification"} {
		contextRequest := knowledgeapi.KnowledgeContextRequest{
			Role:           "reviewer",
			Languages:      []string{"go", "typescript"},
			Task:           "GET health endpoint",
			Phase:          phase,
			AssignedGroups: []string{"architecture"},
		}
		got, err := selectKnowledge(pack, contextRequest)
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

func TestGroupAssignmentSelectsOnlyWhatTheTaskNeeds(t *testing.T) {
	pack := knowledgeapi.KnowledgePack{
		Groups: []knowledgeapi.KnowledgeGroup{{ID: "data"}},
		Entries: []knowledgeapi.KnowledgeEntry{
			{ID: "dna", Load: "bootstrap", Kind: "engineering"},
			{ID: "go", Load: "on-demand", Kind: "standards", Languages: []string{"go"}},
			{
				ID:           "schema",
				Load:         "on-demand",
				Kind:         "guides",
				Group:        "data",
				Capabilities: []string{"data", "schema-documentation"},
			},
			{
				ID:           "recon",
				Load:         "on-demand",
				Kind:         "guides",
				Group:        "data",
				Capabilities: []string{"reconciliation"},
			},
			{
				ID:           "verify",
				Load:         "on-demand",
				Kind:         "skills",
				Group:        "data",
				Capabilities: []string{"quality"},
			},
		},
	}
	ids := func(request knowledgeapi.KnowledgeContextRequest) map[string]bool {
		got, err := selectKnowledge(pack, request)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, e := range got {
			out[e.ID] = true
		}
		return out
	}
	base := knowledgeapi.KnowledgeContextRequest{
		Role:           "developer",
		Languages:      []string{"go"},
		AssignedGroups: []string{"data"},
	}

	simple := base
	simple.Task, simple.Phase = "Write a docs report with repository data", "implement"
	got := ids(simple)
	if !got["dna"] || !got["go"] || got["schema"] || got["recon"] || got["verify"] {
		t.Fatalf("simple task selected %v", got)
	}

	specific := base
	specific.Task, specific.Phase = "Add reconciliation for ledger entries", "implement"
	if got := ids(specific); !got["recon"] || got["schema"] || got["verify"] {
		t.Fatalf("specific task selected %v", got)
	}

	review := base
	review.Task, review.Phase = "Write a docs report", "review"
	if got := ids(review); !got["verify"] || got["schema"] {
		t.Fatalf("review selected %v", got)
	}

	open := base
	if got := ids(open); !got["schema"] || !got["recon"] || !got["verify"] {
		t.Fatalf("a group without a task must stay fully available: %v", got)
	}
}
