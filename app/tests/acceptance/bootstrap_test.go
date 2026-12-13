package acceptance_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/go-logr/logr"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

type instance struct {
	db       *sqlite.Store
	registry *team.Registry
	library  *knowledge.Library
	close    func() error
}

func openInstance(t *testing.T, path string) *instance {
	t.Helper()
	db, err := sqlite.OpenStore(context.Background(), path, sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	return &instance{
		db:       db,
		registry: team.NewRegistry(db, logr.Discard()),
		library:  knowledge.NewLibrary(db, logr.Discard()),
		close:    db.Close,
	}
}

// E2E-01 Clean installation and bootstrap, E2E-02 steps 10-12 (global
// knowledge) and E2E-03 (team configuration), over production storage.
// Preconditions: a new data directory. Expected: no sample data anywhere, the
// manifest imports roles, and every setting survives a restart.
func TestE2E01CleanInstallBootstrapAndRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database := filepath.Join(dir, "data", "ae.sqlite")
	a := openInstance(t, database)

	// Empty states: nothing is seeded.
	agents, err := a.registry.List(ctx)
	if err != nil || len(agents) != 0 {
		t.Fatalf("agents on a new install: %v %+v", err, agents)
	}
	if projects, err := a.db.WorkingProjects(ctx); err != nil || len(projects) != 0 {
		t.Fatalf("projects on a new install: %v %+v", err, projects)
	}
	if list, err := a.db.WorkingIssues(ctx); err != nil || len(list) != 0 {
		t.Fatalf("issues on a new install: %v %+v", err, list)
	}
	// The desktop bridge turns a nil slice into null, which broke the Team page.
	if records, err := a.registry.RoleRecords(ctx); err != nil || records == nil || len(records) != 0 {
		t.Fatalf("role records on a new install must be an empty, non-nil list: %v %#v", err, records)
	}
	if roles, err := a.registry.Roles(ctx, nil); err != nil || len(roles) != 0 {
		t.Fatalf("roles on a new install: %v %+v", err, roles)
	}
	for _, kind := range []knowledgemodel.Kind{knowledgemodel.KindDocument, knowledgemodel.KindDraft} {
		if docs, err := a.library.GlobalKnowledge(ctx, kind, nil); err != nil || len(docs) != 0 {
			t.Fatalf("%s documents on a new install: %v %+v", kind, err, docs)
		}
	}
	if source, err := a.library.KnowledgeSource(ctx, knowledgemodel.Source{}); err != nil || source != (knowledgemodel.Source{}) {
		t.Fatalf("knowledge source on a new install: %v %+v", err, source)
	}
	info, err := os.Stat(database)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("database file: %v %v", err, info)
	}

	// Sync knowledge, then configure a team from it.
	pack := filepath.Join(dir, "engineering-knowledge")
	execfixture.InitRepository(t, pack, map[string]string{".keep": ""})
	for path, body := range map[string]string{
		"knowledge/ENGINEERING.md":          "# Engineering DNA\nVerify everything.\n",
		"knowledge/roles/developer/ROLE.md": "---\ntitle: Developer role\n---\nShip verified changes.\n",
		"knowledge/roles/reviewer/ROLE.md":  "---\ntitle: Reviewer role\n---\nReview the exact diff.\n",
	} {
		full := filepath.Join(pack, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := map[string]any{"schemaVersion": 1, "id": "engineering-knowledge", "version": "1.0.0", "status": "approved", "entries": []map[string]any{
		{"id": "ENGINEERING.md", "path": "knowledge/ENGINEERING.md", "kind": "engineering", "load": "bootstrap", "status": "approved"},
		{"id": "roles.developer.ROLE.md", "path": "knowledge/roles/developer/ROLE.md", "kind": "roles", "load": "bootstrap", "status": "draft", "roles": []string{"developer"}},
		{"id": "roles.reviewer.ROLE.md", "path": "knowledge/roles/reviewer/ROLE.md", "kind": "roles", "load": "bootstrap", "status": "draft", "roles": []string{"reviewer"}},
	}}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pack, "manifest.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	execfixture.Git(t, pack, "add", "-A")
	execfixture.Git(t, pack, "-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", "manifest")
	if _, result, err := a.library.SyncKnowledgeSource(ctx, knowledgemodel.Source{Root: pack, Ref: "main"}); err != nil || result.Added != 2 {
		t.Fatalf("sync: %v %+v", err, result)
	}
	profiles := []teamapi.Profile{
		{
			ID:            "00000000-0000-4000-8000-0000000000a1",
			Name:          "Andrew",
			Username:      "andrew",
			Role:          "Developer",
			Harness:       teammodel.HarnessClaude,
			Model:         "Default",
			KnowledgeRoot: pack,
			Languages:     []string{"go"},
		},
		{
			ID:            "00000000-0000-4000-8000-0000000000a2",
			Name:          "Taylor",
			Username:      "taylor",
			Role:          "Reviewer",
			Harness:       teammodel.HarnessCodex,
			Model:         "Default",
			KnowledgeRoot: pack,
		},
	}
	if err := a.registry.Save(ctx, profiles); err != nil {
		t.Fatal(err)
	}
	// Usernames are unique identifiers.
	dup := profiles[1]
	dup.ID, dup.Name = "00000000-0000-4000-8000-0000000000a3", "Other"
	if err := a.registry.Save(ctx, []teamapi.Profile{dup}); err == nil {
		t.Fatal("a second agent with the same username must be refused")
	}

	// A Director-authored global document reaches the next context; removing
	// it stops that, also after a restart.
	const note = "Always cite the AC id in evidence."
	if _, err := a.library.GlobalKnowledge(ctx, "DOCUMENT", map[string]string{"Review etiquette": note}); err != nil {
		t.Fatal(err)
	}
	context1 := func(a *instance) string {
		preview, err := runtime.NewContextBuilder(a.db, knowledge.BuildKnowledgeContext).BuildExecutionContext(ctx, runtimeapi.ExecutionContextSource{Profile: profiles[0]})
		if err != nil {
			t.Fatal(err)
		}
		return preview.EffectiveInstructions
	}
	text := context1(a)
	if strings.Count(text, note) != 1 || strings.Count(text, "Ship verified changes.") != 1 || !strings.Contains(text, "Verify everything.") {
		t.Fatalf("effective instructions:\n%s", text)
	}

	// Restart: configuration comes back from SQLite alone.
	if err := a.close(); err != nil {
		t.Fatal(err)
	}
	a = openInstance(t, database)
	defer func() {
		if err := a.close(); err != nil {
			t.Error(err)
		}
	}()
	restored, err := a.registry.List(ctx)
	if err != nil || len(restored) != 2 || restored[0].Username != "andrew" || restored[1].Harness != teammodel.HarnessCodex {
		t.Fatalf("team after restart: %v %+v", err, restored)
	}
	if source, err := a.library.KnowledgeSource(ctx, knowledgemodel.Source{}); err != nil || source.Root != pack {
		t.Fatalf("source after restart: %v %v", err, source)
	}
	if text := context1(a); strings.Count(text, note) != 1 || strings.Count(text, "Ship verified changes.") != 1 {
		t.Fatalf("context after restart:\n%s", text)
	}
	remaining, err := a.library.DeleteGlobalKnowledge(ctx, "DOCUMENT", "Review etiquette")
	if err != nil || len(remaining) != 0 {
		t.Fatalf("delete: %v %v", err, remaining)
	}
	if err := a.close(); err != nil {
		t.Fatal(err)
	}
	a = openInstance(t, database)
	if text := context1(a); strings.Contains(text, note) {
		t.Fatalf("a removed document is still injected after restart:\n%s", text)
	}
}
