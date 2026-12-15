package acceptance_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/go-logr/logr"
)

type instance struct {
	db       *sqlite.Store
	registry team.Service
	library  knowledge.Library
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
		registry: team.New(db, logr.Discard()),
		library:  knowledge.NewLibrary(db, logr.Discard()),
		close:    db.Close,
	}
}

func TestE2E01CleanInstallBootstrapAndRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database := filepath.Join(dir, "data", "ae.sqlite")
	a := openInstance(t, database)

	agents, err := a.db.Agents(ctx, models.AgentStatusActive)
	if err != nil || len(agents) != 0 {
		t.Fatalf("agents on a new install: %v %+v", err, agents)
	}
	if projects, err := a.db.Projects(ctx); err != nil || len(projects) != 0 {
		t.Fatalf("projects on a new install: %v %+v", err, projects)
	}
	if list, err := a.db.Issues(ctx); err != nil || len(list) != 0 {
		t.Fatalf("issues on a new install: %v %+v", err, list)
	}
	if records, err := a.db.Roles(ctx); err != nil || records == nil || len(records) != 0 {
		t.Fatalf("role records on a new install must be an empty, non-nil list: %v %#v", err, records)
	}
	for _, status := range []models.KnowledgeStatus{models.KnowledgeStatusPublished, models.KnowledgeStatusDraft} {
		if docs, err := a.library.Save(ctx, status, nil); err != nil || len(docs) != 0 {
			t.Fatalf("%s documents on a new install: %v %+v", status, err, docs)
		}
	}
	if source, _, err := a.library.SyncSource(ctx, models.KnowledgeSource{}); err != nil || source != (models.KnowledgeSource{}) {
		t.Fatalf("knowledge source on a new install: %v %+v", err, source)
	}
	info, err := os.Stat(database)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("database file: %v %v", err, info)
	}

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
	if _, result, err := a.library.SyncSource(ctx, models.KnowledgeSource{Root: pack, Ref: "main"}); err != nil || result.Added != 2 {
		t.Fatalf("sync: %v %+v", err, result)
	}
	roles, err := a.db.Roles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]models.Role{}
	for _, role := range roles {
		byName[role.Name] = role
	}
	profiles := []teamapi.Agent{
		{
			Agent: models.Agent{Name: "Andrew", Username: "andrew", RoleID: byName["Developer"].ID,
				Harness: models.HarnessClaude, Model: "Default", Metadata: models.AgentMetadata{KnowledgeRoot: pack, Languages: []string{"go"}}},
			Role: byName["Developer"],
		},
		{
			Agent: models.Agent{Name: "Taylor", Username: "taylor", RoleID: byName["Reviewer"].ID,
				Harness: models.HarnessCodex, Model: "Default", Metadata: models.AgentMetadata{KnowledgeRoot: pack}},
			Role: byName["Reviewer"],
		},
	}
	for i := range profiles {
		saved, err := a.registry.SaveAgent(ctx, profiles[i].Agent)
		if err != nil {
			t.Fatal(err)
		}
		profiles[i].Agent = saved
	}
	dup := profiles[1]
	dup.ID, dup.Name = 0, "Other"
	if _, err := a.registry.SaveAgent(ctx, dup.Agent); err == nil {
		t.Fatal("a second agent with the same username must be refused")
	}

	const note = "Always cite the AC id in evidence."
	if _, err := a.library.Save(ctx, models.KnowledgeStatusPublished, map[string]string{"Review etiquette": note}); err != nil {
		t.Fatal(err)
	}
	context1 := func(a *instance) string {
		preview, err := runtime.NewContextBuilder(a.db, knowledge.BuildKnowledgeContext).Build(ctx, exemodels.ContextSource{Agent: profiles[0]})
		if err != nil {
			t.Fatal(err)
		}
		return preview.EffectiveInstructions
	}
	text := context1(a)
	if strings.Count(text, note) != 1 || strings.Count(text, "Ship verified changes.") != 1 || !strings.Contains(text, "Verify everything.") {
		t.Fatalf("effective instructions:\n%s", text)
	}

	if err := a.close(); err != nil {
		t.Fatal(err)
	}
	a = openInstance(t, database)
	defer func() {
		if err := a.close(); err != nil {
			t.Error(err)
		}
	}()
	restored, err := a.db.Agents(ctx, models.AgentStatusActive)
	if err != nil || len(restored) != 2 || restored[0].Username != "andrew" || restored[1].Harness != models.HarnessCodex {
		t.Fatalf("team after restart: %v %+v", err, restored)
	}
	if source, _, err := a.library.SyncSource(ctx, models.KnowledgeSource{}); err != nil || source.Root != pack {
		t.Fatalf("source after restart: %v %v", err, source)
	}
	if text := context1(a); strings.Count(text, note) != 1 || strings.Count(text, "Ship verified changes.") != 1 {
		t.Fatalf("context after restart:\n%s", text)
	}
	remaining, err := a.library.Delete(ctx, models.KnowledgeStatusPublished, "Review etiquette")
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
