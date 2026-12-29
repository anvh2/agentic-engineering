package knowledge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
)

func writeKnowledgeFixture(t *testing.T, entries []knowledgeapi.KnowledgeEntry, documents map[string]string) string {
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
	manifest := knowledgeapi.KnowledgePack{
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
	entries := []knowledgeapi.KnowledgeEntry{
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
	contextRequest := knowledgeapi.KnowledgeContextRequest{
		AgentID:   "emma",
		Root:      root,
		Role:      "Developer",
		Languages: []string{"go"},
		Assigned:  []string{"skill"},
	}
	ctx, err := BuildKnowledgeContext(context.Background(), contextRequest)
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
	e := []knowledgeapi.KnowledgeEntry{{ID: "dna", Path: "dna.md", Load: "bootstrap"}, {ID: "review", Path: "review.md", Load: "on-demand", Roles: []string{"reviewer"}}}
	root := writeKnowledgeFixture(t, e, map[string]string{"dna.md": "Hello", "review.md": "Review"})
	_, err := BuildKnowledgeContext(context.Background(), knowledgeapi.KnowledgeContextRequest{Root: root, Role: "developer", Assigned: []string{"review"}})
	if err == nil {
		t.Fatal("expected rejection for foreign role")
	}
	_, err = BuildKnowledgeContext(context.Background(), knowledgeapi.KnowledgeContextRequest{Root: root, Role: "developer", Assigned: []string{"missing"}})
	if err == nil {
		t.Fatal("expected rejection for missing assignment")
	}
}
func TestBuildKnowledgeContextEnforcesBodyBudget(t *testing.T) {
	content := "---\ntitle: Test\n---\n" + strings.Repeat("x", knowledgeBootstrapLimit+1)
	root := writeKnowledgeFixture(t, []knowledgeapi.KnowledgeEntry{{ID: "dna", Path: "dna.md", Kind: "engineering", Load: "bootstrap"}}, map[string]string{"dna.md": content})
	_, err := BuildKnowledgeContext(context.Background(), knowledgeapi.KnowledgeContextRequest{Root: root})
	if err == nil || !strings.Contains(err.Error(), "24 KB") {
		t.Fatalf("expected bootstrap limit error, got %v", err)
	}
}

func TestBuildKnowledgeContextDefersDocumentsThatDoNotFit(t *testing.T) {
	half := strings.Repeat("x", knowledgeBootstrapLimit/2+100)
	root := writeKnowledgeFixture(t, []knowledgeapi.KnowledgeEntry{
		{
			ID:     "dna",
			Path:   "dna.md",
			Kind:   "engineering",
			Load:   "bootstrap",
			Status: "draft",
		},
		{
			ID:     "std.a",
			Path:   "a.md",
			Kind:   "standards",
			Load:   "bootstrap",
			Status: "approved",
		},
		{
			ID:     "std.b",
			Path:   "b.md",
			Kind:   "standards",
			Load:   "bootstrap",
			Status: "draft",
		},
		{
			ID:     "std.c",
			Path:   "c.md",
			Kind:   "standards",
			Load:   "bootstrap",
			Status: "draft",
		},
	}, map[string]string{"dna.md": "Verify everything.", "a.md": half, "b.md": half, "c.md": "small"})
	got, err := BuildKnowledgeContext(context.Background(), knowledgeapi.KnowledgeContextRequest{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if got.Directory != "" {
			if err := os.RemoveAll(got.Directory); err != nil {
				t.Error(err)
			}
		}
	}()
	if len(got.Bootstrap) > knowledgeBootstrapLimit+512 {
		t.Fatalf("bootstrap is %d bytes", len(got.Bootstrap))
	}
	if !slices.Equal(got.Deferred, []string{"std.b"}) || !slices.Contains(got.Available, "std.b") || !strings.Contains(got.Index, "std.b") {
		t.Fatalf("deferred=%v available=%v index=%q", got.Deferred, got.Available, got.Index)
	}
	if !slices.Contains(got.Loaded, "dna") || !slices.Contains(got.Loaded, "std.a") || !slices.Contains(got.Loaded, "std.c") {
		t.Fatalf("loaded=%v", got.Loaded)
	}
	if _, err := os.Stat(filepath.Join(got.Directory, "b.md")); err != nil {
		t.Fatalf("a deferred document must be readable on demand: %v", err)
	}
	reported := false
	for _, e := range got.Events {
		if e.DocumentID == "std.b" && e.Kind == "knowledge.available" && e.Reason == reasonBootstrapBudget {
			reported = true
		}
	}
	if !reported {
		t.Fatalf("deferral not reported: %+v", got.Events)
	}
}

func TestBuildKnowledgeContextVerifiesHash(t *testing.T) {
	root := writeKnowledgeFixture(t, []knowledgeapi.KnowledgeEntry{{ID: "dna", Path: "dna.md", Load: "bootstrap", SHA256: "0000"}}, map[string]string{"dna.md": "real"})
	_, err := BuildKnowledgeContext(context.Background(), knowledgeapi.KnowledgeContextRequest{Root: root})
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("expected checksum error, got %v", err)
	}
}

func TestBuildKnowledgeContextCancelled(t *testing.T) {
	root := writeKnowledgeFixture(t, []knowledgeapi.KnowledgeEntry{
		{ID: "DNA", Path: "dna.md", Load: "bootstrap"},
	}, map[string]string{"dna.md": "content"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := BuildKnowledgeContext(ctx, knowledgeapi.KnowledgeContextRequest{Root: root})
	if err != context.Canceled {
		t.Fatalf("expected context canceled, got %v", err)
	}
}

func TestBuildKnowledgeContextManifestFirstInjectsOnlyBindingContent(t *testing.T) {
	root := writeKnowledgeFixture(t, []knowledgeapi.KnowledgeEntry{
		{
			ID:     "dna",
			Path:   "dna.md",
			Kind:   "engineering",
			Load:   "bootstrap",
			Status: "draft",
			Title:  "DNA",
		},
		{
			ID:     "role.developer",
			Path:   "role.md",
			Kind:   "roles",
			Load:   "bootstrap",
			Status: "draft",
			Roles:  []string{"developer"},
		},
		{
			ID:     "std.autonomy",
			Path:   "autonomy.md",
			Kind:   "standards",
			Load:   "bootstrap",
			Status: "approved",
		},
		{
			ID:          "std.go",
			Path:        "go.md",
			Kind:        "standards",
			Load:        "bootstrap",
			Status:      "draft",
			Description: "Go rules",
			Languages:   []string{"go"},
		},
		{
			ID:          "std.database",
			Path:        "db.md",
			Kind:        "standards",
			Load:        "bootstrap",
			Status:      "draft",
			Description: "Database rules",
		},
	}, map[string]string{
		"dna.md": "DNA-BODY", "role.md": "ROLE-BODY", "autonomy.md": "AUTONOMY-BODY",
		"go.md": "GO-STANDARD-BODY", "db.md": "DATABASE-STANDARD-BODY",
	})
	build := func(manifestFirst bool) knowledgeapi.KnowledgeContext {
		got, err := BuildKnowledgeContext(context.Background(), knowledgeapi.KnowledgeContextRequest{
			Root:          root,
			Role:          "developer",
			Languages:     []string{"go"},
			ManifestFirst: manifestFirst,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if got.Directory != "" {
				if err := os.RemoveAll(got.Directory); err != nil {
					t.Error(err)
				}
			}
		})
		return got
	}

	minimal, full := build(true), build(false)
	for _, want := range []string{"DNA-BODY", "ROLE-BODY", "AUTONOMY-BODY"} {
		if !strings.Contains(minimal.Bootstrap, want) {
			t.Errorf("manifest-first bootstrap lacks %s:\n%s", want, minimal.Bootstrap)
		}
	}
	for _, absent := range []string{"GO-STANDARD-BODY", "DATABASE-STANDARD-BODY"} {
		if strings.Contains(minimal.Bootstrap, absent) {
			t.Errorf("manifest-first bootstrap must not carry %s", absent)
		}
	}
	for _, id := range []string{"std.go", "std.database"} {
		if !strings.Contains(minimal.Index, id) || !slices.Contains(minimal.Available, id) {
			t.Errorf("%s must be discoverable from the manifest index:\n%s", id, minimal.Index)
		}
	}
	if !strings.Contains(minimal.Index, "Go rules") || !strings.Contains(minimal.Index, "go.md") {
		t.Errorf("an index entry must carry its description and path:\n%s", minimal.Index)
	}
	if _, err := os.Stat(filepath.Join(minimal.Directory, "go.md")); err != nil {
		t.Fatalf("a listed document must be readable on demand: %v", err)
	}
	if !slices.Equal(minimal.Deferred, []string{"std.database", "std.go"}) && !slices.Equal(minimal.Deferred, []string{"std.go", "std.database"}) {
		t.Errorf("deferred = %v", minimal.Deferred)
	}
	reported := false
	for _, e := range minimal.Events {
		if e.DocumentID == "std.go" && e.Kind == "knowledge.available" && e.Reason == reasonManifestFirst {
			reported = true
		}
	}
	if !reported {
		t.Errorf("manifest-first deferral not reported: %+v", minimal.Events)
	}
	if !strings.Contains(full.Bootstrap, "GO-STANDARD-BODY") || !strings.Contains(full.Bootstrap, "DATABASE-STANDARD-BODY") {
		t.Errorf("the full mode must keep injecting every bootstrap document:\n%s", full.Bootstrap)
	}
	if len(minimal.Bootstrap) >= len(full.Bootstrap) {
		t.Errorf("manifest-first must shrink the injected bootstrap: %d >= %d", len(minimal.Bootstrap), len(full.Bootstrap))
	}
}

func TestBuildKnowledgeContextIndexNamesResolvedPaths(t *testing.T) {
	root := writeKnowledgeFixture(t, []knowledgeapi.KnowledgeEntry{
		{
			ID:     "dna",
			Path:   "dna.md",
			Kind:   "engineering",
			Load:   "bootstrap",
			Status: "draft",
		},
		{
			ID:        "go",
			Title:     "Go rules",
			Path:      "standards/go/STANDARD.md",
			Kind:      "standards",
			Load:      "on-demand",
			Status:    "approved",
			Languages: []string{"go"},
		},
	}, map[string]string{"dna.md": "Verify everything.", "standards/go/STANDARD.md": "Go rules body"})
	got, err := BuildKnowledgeContext(context.Background(), knowledgeapi.KnowledgeContextRequest{Root: root, Languages: []string{"go"}})
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(got.Directory)
	want := filepath.Join(got.Directory, "standards", "go", "STANDARD.md")
	if !strings.Contains(got.Index, " | "+want+"\n") {
		t.Fatalf("index must carry the resolved path %q:\n%s", want, got.Index)
	}
	if body, err := os.ReadFile(want); err != nil || string(body) != "Go rules body" {
		t.Fatalf("resolved path unreadable: %v %q", err, body)
	}
	if strings.Contains(got.Bootstrap, "Go rules body") {
		t.Fatal("on-demand content must not be injected")
	}
}

func TestBuildKnowledgeContextOnDemandInjectsNothing(t *testing.T) {
	root := writeKnowledgeFixture(t, []knowledgeapi.KnowledgeEntry{
		{ID: "dna", Path: "dna.md", Kind: "engineering", Load: "bootstrap", Status: "draft", Title: "DNA"},
		{ID: "role.developer", Path: "roles/developer.md", Kind: "roles", Load: "bootstrap", Roles: []string{"developer"}},
		{ID: "std.go", Path: "go.md", Load: "on-demand", Description: "Go rules", Languages: []string{"go"}},
	}, map[string]string{"dna.md": "DNA-BODY", "roles/developer.md": "ROLE-BODY", "go.md": "GO-BODY"})

	if _, err := BuildKnowledgeContext(context.Background(), knowledgeapi.KnowledgeContextRequest{
		Root: root, Role: "developer", OnDemand: true,
	}); err == nil {
		t.Fatal("on-demand knowledge without a stable directory must fail")
	}
	dir := filepath.Join(t.TempDir(), "knowledge")
	got, err := BuildKnowledgeContext(context.Background(), knowledgeapi.KnowledgeContextRequest{
		Root: root, Role: "developer", Languages: []string{"go"}, OnDemand: true, MaterializeDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Bootstrap != "" {
		t.Fatalf("on-demand mode injected documents:\n%s", got.Bootstrap)
	}
	if got.Directory != dir {
		t.Fatalf("directory = %q, want %q", got.Directory, dir)
	}
	raw, err := os.ReadFile(filepath.Join(dir, knowledgeapi.IndexFile))
	if err != nil {
		t.Fatal(err)
	}
	var index knowledgeapi.KnowledgeIndex
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatal(err)
	}
	if index.Role != "developer" || index.Pack != "fixture-knowledge" || index.Documents[1].Title != "role.developer" {
		t.Fatalf("index header = %+v", index)
	}
	required := map[string]bool{}
	for _, document := range index.Documents {
		required[document.ID] = document.Required
		body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(document.Path)))
		if err != nil || len(body) == 0 {
			t.Fatalf("%s at %q: %v", document.ID, document.Path, err)
		}
	}
	want := map[string]bool{"dna": true, "role.developer": true, "std.go": false}
	if len(required) != len(want) {
		t.Fatalf("indexed = %v, want %v", required, want)
	}
	for id, need := range want {
		if have, ok := required[id]; !ok || have != need {
			t.Fatalf("%s required = %v (listed %v), want %v", id, have, ok, need)
		}
	}
}

// Inlining the mandatory tier gives a chat session what Working injects: the
// Engineering DNA, the role and approved bootstrap standards. Everything else
// stays on demand, and the default still injects nothing.
func TestBuildKnowledgeContextInlineMandatoryInjectsTheTierWorkingInjects(t *testing.T) {
	root := writeKnowledgeFixture(t, []knowledgeapi.KnowledgeEntry{
		{ID: "dna", Path: "dna.md", Kind: "engineering", Load: "bootstrap", Status: "approved", Title: "DNA"},
		{ID: "role.developer", Path: "roles/developer.md", Kind: "roles", Load: "bootstrap", Status: "approved", Roles: []string{"developer"}},
		{ID: "std.security", Path: "security.md", Kind: "standards", Load: "bootstrap", Status: "approved", Title: "Security"},
		{ID: "std.draft", Path: "draft.md", Kind: "standards", Load: "bootstrap", Status: "draft", Title: "Draft"},
		{ID: "std.go", Path: "go.md", Kind: "standards", Load: "on-demand", Status: "approved", Languages: []string{"go"}},
	}, map[string]string{"dna.md": "DNA-BODY", "roles/developer.md": "ROLE-BODY", "security.md": "SECURITY-BODY", "draft.md": "DRAFT-BODY", "go.md": "GO-BODY"})
	build := func(inline bool) knowledgeapi.KnowledgeContext {
		t.Helper()
		got, err := BuildKnowledgeContext(context.Background(), knowledgeapi.KnowledgeContextRequest{
			Root: root, Role: "developer", Languages: []string{"go"}, OnDemand: true, InlineMandatory: inline, MaterializeDir: filepath.Join(t.TempDir(), "knowledge"),
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	plain := build(false)
	if plain.Bootstrap != "" {
		t.Fatalf("the default on-demand context injects nothing: %q", plain.Bootstrap)
	}
	inline := build(true)
	for _, want := range []string{"DNA-BODY", "ROLE-BODY", "SECURITY-BODY"} {
		if !strings.Contains(inline.Bootstrap, want) {
			t.Errorf("the mandatory tier lacks %s:\n%s", want, inline.Bootstrap)
		}
	}
	for _, left := range []string{"DRAFT-BODY", "GO-BODY"} {
		if strings.Contains(inline.Bootstrap, left) {
			t.Errorf("%s must stay on demand", left)
		}
	}
	if loaded := slices.Sorted(slices.Values(inline.Loaded)); !slices.Equal(loaded, []string{"dna", "role.developer", "std.security"}) {
		t.Fatalf("loaded = %v", inline.Loaded)
	}
	for _, id := range []string{"std.draft", "std.go"} {
		if !slices.Contains(inline.Available, id) {
			t.Errorf("%s must be listed as available on demand: %v", id, inline.Available)
		}
	}
	if inline.EstimatedTokens < int64(len(inline.Bootstrap))/4 {
		t.Fatalf("the estimate must cover the injected text: %d for %d bytes", inline.EstimatedTokens, len(inline.Bootstrap))
	}
}
