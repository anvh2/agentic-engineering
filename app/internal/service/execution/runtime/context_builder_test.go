package runtime_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"

	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"

	storage "github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

// openContextBuilderDB opens a fresh SQLite database and returns a
// ContextBuilder backed by its coordination store.
func openContextBuilderDB(t *testing.T) (*sql.DB, *storage.Store, *runtime.ContextBuilder) {
	t.Helper()
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "ctx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close context builder database: %v", err)
		}
	})
	coord := storage.NewStore(db)
	return db, coord, runtime.NewContextBuilder(coord, knowledge.BuildKnowledgeContext)
}

// TestContextBuilderResolvesRoleInstructions verifies that the builder resolves
// role instructions from SQLite and includes them in the preview.
func TestContextBuilderResolvesRoleInstructions(t *testing.T) {
	ctx := context.Background()
	_, coord, builder := openContextBuilderDB(t)

	if err := coord.SaveRoles(ctx, map[string]string{
		"Developer": "# Developer\nVerify before delivering.",
	}); err != nil {
		t.Fatal(err)
	}

	profile := teamapi.Profile{
		ID:       "00000000-0000-4000-8000-000000000001",
		Name:     "Alex",
		Username: "alex",
		Role:     "Developer",
		Harness:  "CLAUDE",
	}
	preview, err := builder.BuildExecutionContext(ctx, runtimeapi.ExecutionContextSource{Profile: profile})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Role != "Developer" {
		t.Errorf("role = %q, want Developer", preview.Role)
	}
	if preview.RoleInstructions == "" {
		t.Error("role instructions must be non-empty")
	}
	if preview.AgentID != profile.ID {
		t.Errorf("agent id = %q, want %q", preview.AgentID, profile.ID)
	}
	if preview.BuiltAt == "" {
		t.Error("built-at must be set")
	}
	if preview.IssueSpecificNote == "" {
		t.Error("issue-specific note must be set")
	}
}

// TestContextBuilderResolvesGlobalKnowledge verifies that global knowledge
// documents from SQLite appear in the preview.
func TestContextBuilderResolvesGlobalKnowledge(t *testing.T) {
	ctx := context.Background()
	_, coord, builder := openContextBuilderDB(t)

	if err := coord.SaveGlobalKnowledge(ctx, "DOCUMENT", map[string]string{
		"Engineering principles": "Simplicity first.",
		"Working methodology":    "Discover → verify.",
	}); err != nil {
		t.Fatal(err)
	}

	profile := teamapi.Profile{
		ID:       "agent-1",
		Name:     "Sam",
		Username: "sam",
		Role:     "Reviewer",
		Harness:  "CODEX",
	}
	preview, err := builder.BuildExecutionContext(ctx, runtimeapi.ExecutionContextSource{Profile: profile})
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.GlobalDocuments) != 2 {
		t.Fatalf("global documents = %d, want 2", len(preview.GlobalDocuments))
	}
	if preview.GlobalDocuments["Engineering principles"] != "Simplicity first." {
		t.Errorf("unexpected document content: %q", preview.GlobalDocuments["Engineering principles"])
	}
}

// TestContextBuilderResolvesKnowledgeRoot verifies that when the profile has
// no KnowledgeRoot, the builder falls back to the persisted knowledge source.
func TestContextBuilderResolvesKnowledgeRoot(t *testing.T) {
	ctx := context.Background()
	_, coord, builder := openContextBuilderDB(t)

	root := t.TempDir()
	if err := coord.SaveKnowledgeSource(ctx, knowledgemodel.Source{
		Root: root, Repository: "https://example.com/knowledge", Ref: "main",
	}); err != nil {
		t.Fatal(err)
	}

	profile := teamapi.Profile{
		ID:       "agent-2",
		Name:     "Kim",
		Username: "kim",
		Role:     "Developer",
		Harness:  "CLAUDE",
	}
	preview, err := builder.BuildExecutionContext(ctx, runtimeapi.ExecutionContextSource{Profile: profile})
	if err != nil {
		t.Fatal(err)
	}
	if preview.KnowledgeRoot != root {
		t.Errorf("knowledge root = %q, want %q", preview.KnowledgeRoot, root)
	}
}

// TestContextBuilderAppliesProjectConfiguration verifies that the project
// profile and knowledge appear in the preview.
func TestContextBuilderAppliesProjectConfiguration(t *testing.T) {
	ctx := context.Background()
	_, _, builder := openContextBuilderDB(t)

	project := &projectapi.Project{
		ID:   "project-1",
		Name: "Agentic Engineering",
		Profile: projectmodel.ProjectProfile{
			Application:  "desktop",
			Instructions: "Follow repository AGENTS.md.",
		},
		Knowledge: map[string]string{
			"overview": "Go + Wails desktop agent runtime.",
		},
	}
	profile := teamapi.Profile{
		ID:       "agent-3",
		Name:     "Pat",
		Username: "pat",
		Role:     "Developer",
		Harness:  "CODEX",
	}
	preview, err := builder.BuildExecutionContext(ctx, runtimeapi.ExecutionContextSource{
		Profile: profile,
		Project: project,
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.ProjectID != "project-1" {
		t.Errorf("project id = %q, want project-1", preview.ProjectID)
	}
	if preview.ProjectName != "Agentic Engineering" {
		t.Errorf("project name = %q, want Agentic Engineering", preview.ProjectName)
	}
	if preview.ProjectProfile == nil || preview.ProjectProfile.Instructions == "" {
		t.Error("project profile instructions must be set")
	}
	if preview.ProjectKnowledge["overview"] != "Go + Wails desktop agent runtime." {
		t.Errorf("project knowledge: %v", preview.ProjectKnowledge)
	}
}

// TestContextBuilderExcludesDrafts verifies that unpublished drafts from the
// global_knowledge table are not injected into the preview bootstrap.
func TestContextBuilderExcludesDrafts(t *testing.T) {
	ctx := context.Background()
	_, coord, builder := openContextBuilderDB(t)

	if err := coord.SaveGlobalKnowledge(ctx, "DOCUMENT", map[string]string{
		"Approved rule": "This rule is approved.",
	}); err != nil {
		t.Fatal(err)
	}
	// Drafts are stored under the DRAFT kind and must NOT appear in DOCUMENT queries.
	if err := coord.SaveGlobalKnowledge(ctx, "DRAFT", map[string]string{
		"Unpublished draft": "This draft must not be injected.",
	}); err != nil {
		t.Fatal(err)
	}

	profile := teamapi.Profile{
		ID:       "agent-4",
		Name:     "Jamie",
		Username: "jamie",
		Role:     "Developer",
		Harness:  "CLAUDE",
	}
	preview, err := builder.BuildExecutionContext(ctx, runtimeapi.ExecutionContextSource{Profile: profile})
	if err != nil {
		t.Fatal(err)
	}
	for name := range preview.GlobalDocuments {
		if name == "Unpublished draft" {
			t.Error("DRAFT must not appear in preview GlobalDocuments")
		}
	}
	if _, ok := preview.GlobalDocuments["Approved rule"]; !ok {
		t.Error("approved document must appear in preview")
	}
}

// TestContextBuilderPreviewIsReadOnly verifies that the preview does not
// create any execution or write any run record.
func TestContextBuilderPreviewIsReadOnly(t *testing.T) {
	ctx := context.Background()
	db, _, builder := openContextBuilderDB(t)

	profile := teamapi.Profile{
		ID:       "agent-5",
		Name:     "Sasha",
		Username: "sasha",
		Role:     "Reviewer",
		Harness:  "CODEX",
	}
	if _, err := builder.BuildExecutionContext(ctx, runtimeapi.ExecutionContextSource{Profile: profile}); err != nil {
		t.Fatal(err)
	}

	// No execution or objective must have been created.
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM execution_participants").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("BuildExecutionContext created %d participants, want 0", count)
	}
}

// TestContextBuilderPreviewIsDeterministic verifies that two calls with
// identical inputs produce structurally identical previews.
func TestContextBuilderPreviewIsDeterministic(t *testing.T) {
	ctx := context.Background()
	_, coord, builder := openContextBuilderDB(t)

	if err := coord.SaveRoles(ctx, map[string]string{"Developer": "Build and verify."}); err != nil {
		t.Fatal(err)
	}

	profile := teamapi.Profile{
		ID:       "agent-6",
		Name:     "Robin",
		Username: "robin",
		Role:     "Developer",
		Harness:  "CLAUDE",
	}
	src := runtimeapi.ExecutionContextSource{Profile: profile}

	p1, err := builder.BuildExecutionContext(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := builder.BuildExecutionContext(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	// BuiltAt may differ; zero it for comparison.
	p1.BuiltAt, p2.BuiltAt = "", ""
	b1, _ := json.Marshal(p1)
	b2, _ := json.Marshal(p2)
	if string(b1) != string(b2) {
		t.Errorf("previews differ:\n%s\n%s", b1, b2)
	}
}

// TestContextBuilderWithKnowledgePackSelectsByRole verifies that bootstrap
// knowledge is loaded when a knowledge root with a valid pack is configured.
func TestContextBuilderWithKnowledgePackSelectsByRole(t *testing.T) {
	root := buildKnowledgePackFixture(t)
	ctx := context.Background()
	_, _, builder := openContextBuilderDB(t)

	profile := teamapi.Profile{
		ID:            "agent-7",
		Name:          "Sam",
		Username:      "sam",
		Role:          "developer",
		Harness:       "CLAUDE",
		KnowledgeRoot: root,
		Languages:     []string{"go"},
	}
	preview, err := builder.BuildExecutionContext(ctx, runtimeapi.ExecutionContextSource{Profile: profile})
	if err != nil {
		t.Fatal(err)
	}
	if preview.KnowledgeVersion == "unavailable" {
		t.Fatalf("knowledge unavailable: %s", preview.KnowledgeStatus)
	}
}

// buildKnowledgePackFixture creates a minimal valid knowledge pack in a temp dir.
func buildKnowledgePackFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	docDir := filepath.Join(root, "knowledge")
	if err := os.MkdirAll(docDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docDir, "ENGINEERING.md"), []byte("# Engineering\nSimplicity."), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"schemaVersion": 1,
		"id":            "fixture-knowledge",
		"version":       "1.0.0",
		"status":        "approved",
		"entries": []map[string]any{
			{
				"id":        "eng-dna",
				"path":      "knowledge/ENGINEERING.md",
				"kind":      "engineering",
				"load":      "bootstrap",
				"status":    "approved",
				"roles":     []string{},
				"languages": []string{},
			},
		},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return root
}
