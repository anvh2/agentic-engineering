package knowledge_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	teamSvc "github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/go-logr/logr"
)

type packRole struct{ dir, title, body string }

func writePack(t *testing.T, root, version string, roles []packRole) {
	t.Helper()
	files := map[string]string{"knowledge/ENGINEERING.md": "# Engineering DNA\nVerify everything.\n"}
	entries := []map[string]any{{
		"id": "ENGINEERING.md", "path": "knowledge/ENGINEERING.md", "kind": "engineering", "load": "bootstrap", "status": "approved",
	}}
	for _, r := range roles {
		path := fmt.Sprintf("knowledge/roles/%s/ROLE.md", r.dir)
		files[path] = fmt.Sprintf("---\ntitle: %s\n---\n%s\n", r.title, r.body)
		entries = append(entries, map[string]any{
			"id": "roles." + r.dir + ".ROLE.md", "title": r.title, "path": path, "kind": "roles",
			"load": "bootstrap", "status": "draft", "roles": []string{r.dir},
		})
	}
	raw, err := json.Marshal(map[string]any{
		"schemaVersion": 1, "id": "engineering-knowledge", "version": version, "status": "approved", "entries": entries,
	})
	if err != nil {
		t.Fatal(err)
	}
	files["manifest.json"] = string(raw)
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		execfixture.InitRepository(t, root, map[string]string{".keep": ""})
	}
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	execfixture.Git(t, root, "add", "-A")
	execfixture.Git(t, root, "-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "--quiet", "--allow-empty", "-m", "pack "+version)
}

type app struct {
	db       *sqliteHandle
	registry teamSvc.Service
	library  knowledge.Library
	store    *sqlite.Store
}

type sqliteHandle struct{ close func() error }

func open(t *testing.T, path string) *app {
	t.Helper()
	db, err := sqlite.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	store := sqlite.NewStore(db)
	return &app{
		db:       &sqliteHandle{close: db.Close},
		registry: teamSvc.New(store, logr.Discard()),
		library:  knowledge.NewLibrary(store, logr.Discard()),
		store:    store,
	}
}

func (a *app) close(t *testing.T) {
	t.Helper()
	if err := a.db.close(); err != nil {
		t.Fatal(err)
	}
}

func (a *app) sync(t *testing.T, root string) teamapi.RoleSyncResult {
	t.Helper()
	_, result, err := a.library.SyncSource(context.Background(), models.KnowledgeSource{Root: root, Ref: "test"})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	return result
}

func (a *app) records(t *testing.T) map[string]models.Role {
	t.Helper()
	records, err := a.store.Roles(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]models.Role{}
	for _, r := range records {
		byName[r.Name] = r
	}
	return byName
}

func TestKnowledgeRolesLifecycle(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	root := filepath.Join(dir, "engineering-knowledge")
	database := filepath.Join(dir, "ae.db")
	standard := []packRole{
		{"architect", "Architect role", "Design boundaries."},
		{"developer", "Developer role", "Implement scoped changes and report evidence."},
		{"lead", "Lead role", "Coordinate the team."},
		{"reviewer", "Reviewer role", "Review the exact diff."},
	}
	writePack(t, root, "1.0.0", standard)
	a := open(t, database)

	first := a.sync(t, root)
	if first.Added != 4 || first.Updated != 0 || len(first.Conflicts) != 0 {
		t.Fatalf("initial import: %+v", first)
	}
	roles := a.records(t)
	for _, name := range []string{"Architect", "Developer", "Lead", "Reviewer"} {
		r, ok := roles[name]
		if !ok || r.Metadata.Import == nil || r.Metadata.Import.SourceID != "engineering-knowledge" || r.Metadata.Import.Version != "1.0.0" ||
			len(r.Metadata.Import.Revision) != 40 || len(r.Metadata.Import.Checksum) != 64 || r.Metadata.Import.StableID != "roles."+strings.ToLower(name)+".ROLE.md" {
			t.Fatalf("role %s: %+v", name, r)
		}
		if strings.Contains(r.Instructions, "title:") {
			t.Fatalf("front matter leaked into %s: %q", name, r.Instructions)
		}
	}

	again := a.sync(t, root)
	if again.Added != 0 || again.Updated != 0 || again.Unchanged != 4 || again.Removed != 0 {
		t.Fatalf("repeated sync: %+v", again)
	}

	for _, agent := range []models.Agent{
		{Name: "Alex", Username: "alex", RoleID: roles["Lead"].ID, Harness: models.HarnessClaude, Model: "Default"},
		{Name: "Andrew", Username: "andrew", RoleID: roles["Developer"].ID, Harness: models.HarnessClaude, Model: "Default"},
	} {
		if _, err := a.registry.SaveAgent(ctx, agent); err != nil {
			t.Fatal(err)
		}
	}
	security, err := a.registry.SaveRole(ctx, models.Role{Name: "Security Auditor", Instructions: "Check threat models."})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.registry.SaveRole(ctx, models.Role{Name: "Tester", Instructions: "My own tester text."}); err != nil {
		t.Fatal(err)
	}

	developer := roles["Developer"]
	developer.Instructions = "tampered"
	if _, err := a.registry.SaveRole(ctx, developer); err != nil {
		t.Fatalf("editing an imported role: %v", err)
	}
	security.Instructions = "Check threat models and secrets."
	if _, err := a.registry.SaveRole(ctx, security); err != nil {
		t.Fatalf("editing a custom role: %v", err)
	}

	writePack(t, root, "1.1.0", []packRole{
		{"developer", "Developer role", "Implement scoped changes, test behavior and report evidence."},
		{"reviewer", "Reviewer role", "Review the exact diff."},
		{"tester", "Tester role", "Pack tester text."},
		{"release-manager", "Release manager role", "Cut releases."},
	})
	before := a.records(t)
	update := a.sync(t, root)
	if update.Added != 1 || update.Updated != 2 || update.Unchanged != 0 || update.Removed != 1 || update.Deactivated != 1 ||
		len(update.Conflicts) != 1 || update.Conflicts[0] != "Tester" {
		t.Fatalf("source update: %+v", update)
	}
	after := a.records(t)
	if after["Developer"].Instructions == before["Developer"].Instructions || after["Developer"].Metadata.Import.Version != "1.1.0" ||
		after["Developer"].Metadata.Import.Revision == before["Developer"].Metadata.Import.Revision ||
		after["Developer"].Metadata.Import.StableID != before["Developer"].Metadata.Import.StableID {
		t.Fatalf("developer was not updated in place: %+v", after["Developer"])
	}
	if _, ok := after["Architect"]; ok {
		t.Fatal("an unused role removed by the source must be deleted")
	}
	if lead, ok := after["Lead"]; !ok || lead.Status != models.RoleStatusInactive || lead.Instructions != before["Lead"].Instructions {
		t.Fatalf("a role used by an agent must be kept and retired: %+v", after["Lead"])
	}
	if after["Tester"].Metadata.Import != nil || after["Tester"].Instructions != "My own tester text." {
		t.Fatalf("custom role was overwritten: %+v", after["Tester"])
	}
	if after["Security Auditor"].Metadata.Import != nil || !strings.Contains(after["Security Auditor"].Instructions, "secrets") {
		t.Fatalf("custom role changed: %+v", after["Security Auditor"])
	}
	if after["Release Manager"].Metadata.Import == nil {
		t.Fatalf("new role missing: %+v", after["Release Manager"])
	}
	agents, err := a.store.Agents(ctx, models.AgentStatusActive)
	if err != nil || len(agents) != 2 {
		t.Fatalf("agents after sync: %v %+v", err, agents)
	}

	broken := filepath.Join(dir, "broken")
	writePack(t, broken, "9.9.9", standard)
	if err := os.Remove(filepath.Join(broken, "knowledge", "roles", "developer", "ROLE.md")); err != nil {
		t.Fatal(err)
	}
	selected, _, err := a.library.SyncSource(ctx, models.KnowledgeSource{})
	if err != nil || selected.Root != root {
		t.Fatalf("selected source: %v %v", err, selected)
	}
	if _, _, err := a.library.SyncSource(ctx, models.KnowledgeSource{Root: broken}); !errors.Is(err, erp.KnowledgeFailed) {
		t.Fatalf("broken source: %v", err)
	}
	if kept, _, err := a.library.SyncSource(ctx, models.KnowledgeSource{}); err != nil || kept.Root != root {
		t.Fatalf("a failed sync replaced the previous source: %v %v", err, kept)
	}
	if got := a.records(t); got["Developer"].Metadata.Import.Version != "1.1.0" || len(got) != len(after) {
		t.Fatalf("a failed sync changed roles: %+v", got)
	}

	a.close(t)
	a = open(t, database)
	defer a.close(t)
	restarted := a.records(t)
	if len(restarted) != len(after) || restarted["Developer"].Metadata.Import.Checksum != after["Developer"].Metadata.Import.Checksum ||
		restarted["Lead"].Status != models.RoleStatusInactive {
		t.Fatalf("restart lost roles: %+v", restarted)
	}
	if noop := a.sync(t, root); noop.Added+noop.Updated+noop.Removed+noop.Deactivated != 0 {
		t.Fatalf("sync after restart: %+v", noop)
	}

	builder := runtime.NewContextBuilder(a.store, knowledge.BuildKnowledgeContext)
	profile := teamapi.Agent{
		Agent: models.Agent{
			ID:       2,
			Name:     "Andrew",
			Username: "andrew",
			Harness:  models.HarnessClaude,
			Metadata: models.AgentMetadata{KnowledgeRoot: root},
		},
		Role: restarted["Developer"],
	}
	preview, err := builder.Build(ctx, exemodels.ContextSource{Agent: profile})
	if err != nil {
		t.Fatal(err)
	}
	const marker = "test behavior and report evidence"
	if n := strings.Count(preview.EffectiveInstructions, marker); n != 1 {
		t.Fatalf("role instructions injected %d times:\n%s", n, preview.EffectiveInstructions)
	}
	if !strings.Contains(preview.EffectiveInstructions, "Verify everything.") {
		t.Fatalf("engineering DNA missing:\n%s", preview.EffectiveInstructions)
	}
	for _, id := range preview.LoadedDocuments {
		if strings.HasPrefix(id, "roles.") {
			t.Fatalf("role document %s was injected beside the SQLite role", id)
		}
	}

	profile.Role = models.Role{Name: "Reviewer"}
	fallback, err := builder.Build(ctx, exemodels.ContextSource{Agent: profile})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(fallback.EffectiveInstructions, "Review the exact diff."); n != 1 {
		t.Fatalf("fallback role document injected %d times", n)
	}
}

func TestSyncRealEngineeringKnowledge(t *testing.T) {
	root := os.Getenv("AE_KNOWLEDGE_ROOT")
	if root == "" {
		t.Skip("AE_KNOWLEDGE_ROOT is not set")
	}
	a := open(t, filepath.Join(t.TempDir(), "ae.db"))
	defer a.close(t)
	result := a.sync(t, root)
	roles := a.records(t)
	t.Logf("sync result %+v; %d roles", result, len(roles))
	for _, name := range []string{"Architect", "Developer", "Lead", "Reviewer"} {
		if r, ok := roles[name]; !ok || r.Metadata.Import == nil || r.Instructions == "" {
			t.Fatalf("role %s missing or empty: %+v", name, r)
		}
	}
	if again := a.sync(t, root); again.Added+again.Updated+again.Removed != 0 {
		t.Fatalf("second sync changed roles: %+v", again)
	}
}

func TestRealPackBootstrapSizeAndNoDuplicateRole(t *testing.T) {
	root := os.Getenv("AE_KNOWLEDGE_ROOT")
	if root == "" {
		t.Skip("AE_KNOWLEDGE_ROOT is not set")
	}
	ctx := context.Background()
	a := open(t, filepath.Join(t.TempDir(), "ae.db"))
	defer a.close(t)
	a.sync(t, root)
	roles := a.records(t)
	builder := runtime.NewContextBuilder(a.store, knowledge.BuildKnowledgeContext)
	for _, role := range []string{"Architect", "Developer", "Lead", "Reviewer"} {
		for _, languages := range [][]string{nil, {"go"}, {"go", "typescript"}} {
			profile := teamapi.Agent{
				Agent: models.Agent{
					ID:       1,
					Name:     "X",
					Username: "x",
					Harness:  models.HarnessClaude,
					Metadata: models.AgentMetadata{KnowledgeRoot: root, Languages: languages},
				},
				Role: roles[role],
			}
			preview, err := builder.Build(ctx, exemodels.ContextSource{Agent: profile})
			if err != nil || preview.KnowledgeVersion == "unavailable" {
				t.Fatalf("%s %v: %v %s", role, languages, err, preview.KnowledgeStatus)
			}
			if len(preview.BootstrapContent) > 24*1024 {
				t.Fatalf("%s %v: bootstrap body is %d bytes, above the 24 KB budget", role, languages, len(preview.BootstrapContent))
			}
			first := strings.SplitN(preview.RoleInstructions, "\n", 3)
			marker := strings.TrimSpace(first[len(first)-1])
			if n := strings.Count(preview.EffectiveInstructions, marker); n != 1 {
				t.Fatalf("%s %v: role instructions appear %d times", role, languages, n)
			}
			for _, id := range preview.LoadedDocuments {
				if strings.HasPrefix(id, "roles.") {
					t.Fatalf("%s %v: role document %s injected beside the stored role", role, languages, id)
				}
			}
			t.Logf("%-9s langs=%-12v bootstrap=%5d B documents=%2d on-demand=%2d effective=%5d B ~%d tokens", role, languages,
				len(preview.BootstrapContent), len(preview.LoadedDocuments), len(preview.AvailableDocuments), len(preview.EffectiveInstructions), preview.EstimatedTokens)
		}
	}
}
