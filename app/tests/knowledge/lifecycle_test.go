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

	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/go-logr/logr"

	teamSvc "github.com/anvh2/agentic-engineering/app/internal/service/team"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// E2E-02 Knowledge lifecycle (roles). Real SQLite, a real Git checkout of a
// manifest pack, the real Team registry and the real execution context builder.
// Native agents are not involved.

type packRole struct{ dir, title, body string }

// writePack writes a pack with the given roles into a Git checkout and
// commits it, so the sync records a real revision.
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
	registry *teamSvc.Registry
	library  *knowledge.Library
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
		registry: teamSvc.NewRegistry(store, logr.Discard()),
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
	_, result, err := a.library.SyncKnowledgeSource(context.Background(), knowledgemodel.Source{Root: root, Ref: "test"})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	return result
}

func (a *app) records(t *testing.T) map[string]team.Role {
	t.Helper()
	records, err := a.registry.RoleRecords(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]team.Role{}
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

	// Initial import: roles come from the manifest, not from a hardcoded list.
	first := a.sync(t, root)
	if first.Added != 4 || first.Updated != 0 || len(first.Conflicts) != 0 {
		t.Fatalf("initial import: %+v", first)
	}
	roles := a.records(t)
	for _, name := range []string{"Architect", "Developer", "Lead", "Reviewer"} {
		r, ok := roles[name]
		if !ok || r.Origin != team.RoleImported || r.SourceID != "engineering-knowledge" || r.Version != "1.0.0" ||
			len(r.Revision) != 40 || len(r.Checksum) != 64 || r.StableID != "roles."+strings.ToLower(name)+".ROLE.md" {
			t.Fatalf("role %s: %+v", name, r)
		}
		if strings.Contains(r.Instructions, "title:") {
			t.Fatalf("front matter leaked into %s: %q", name, r.Instructions)
		}
	}

	// Repeated sync of the same revision is idempotent.
	again := a.sync(t, root)
	if again.Added != 0 || again.Updated != 0 || again.Unchanged != 4 || again.Removed != 0 {
		t.Fatalf("repeated sync: %+v", again)
	}

	// An agent references Lead; the Director adds a custom role and one that
	// will collide with a future pack role.
	if err := a.registry.Save(ctx, []teamapi.Profile{{
		ID:       "00000000-0000-4000-8000-000000000001",
		Name:     "Alex",
		Username: "alex",
		Role:     "Lead",
		Harness:  team.HarnessClaude,
		Model:    "Default",
	}, {
		ID:       "00000000-0000-4000-8000-000000000002",
		Name:     "Andrew",
		Username: "andrew",
		Role:     "Developer",
		Harness:  team.HarnessClaude,
		Model:    "Default",
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.registry.Roles(ctx, map[string]string{"Security Auditor": "Check threat models.", "Tester": "My own tester text."}); err != nil {
		t.Fatal(err)
	}

	// Imported roles are read-only; custom roles stay editable.
	if _, err := a.registry.Roles(ctx, map[string]string{"Developer": "tampered"}); !errors.Is(err, erp.Conflict) {
		t.Fatalf("editing an imported role: %v", err)
	}
	if _, err := a.registry.Roles(ctx, map[string]string{"Security Auditor": "Check threat models and secrets."}); err != nil {
		t.Fatalf("editing a custom role: %v", err)
	}

	// A new source revision: Developer text changes, Architect disappears,
	// Lead disappears while an agent uses it, a Tester role collides with a
	// custom role and a new role appears.
	writePack(t, root, "1.1.0", []packRole{
		{"developer", "Developer role", "Implement scoped changes, test behavior and report evidence."},
		{"reviewer", "Reviewer role", "Review the exact diff."},
		{"tester", "Tester role", "Pack tester text."},
		{"release-manager", "Release manager role", "Cut releases."},
	})
	before := a.records(t)
	update := a.sync(t, root)
	if update.Added != 1 || update.Updated != 1 || update.Unchanged != 1 || update.Removed != 1 || update.Retired != 1 ||
		len(update.Conflicts) != 1 || update.Conflicts[0] != "Tester" {
		t.Fatalf("source update: %+v", update)
	}
	after := a.records(t)
	if after["Developer"].Instructions == before["Developer"].Instructions || after["Developer"].Version != "1.1.0" ||
		after["Developer"].Revision == before["Developer"].Revision || after["Developer"].StableID != before["Developer"].StableID {
		t.Fatalf("developer was not updated in place: %+v", after["Developer"])
	}
	if _, ok := after["Architect"]; ok {
		t.Fatal("an unused role removed by the source must be deleted")
	}
	if lead, ok := after["Lead"]; !ok || !lead.Retired || lead.Instructions != before["Lead"].Instructions {
		t.Fatalf("a role used by an agent must be kept and retired: %+v", after["Lead"])
	}
	if after["Tester"].Origin != team.RoleCustom || after["Tester"].Instructions != "My own tester text." {
		t.Fatalf("custom role was overwritten: %+v", after["Tester"])
	}
	if after["Security Auditor"].Origin != team.RoleCustom || !strings.Contains(after["Security Auditor"].Instructions, "secrets") {
		t.Fatalf("custom role changed: %+v", after["Security Auditor"])
	}
	if after["Release Manager"].Origin != team.RoleImported {
		t.Fatalf("new role missing: %+v", after["Release Manager"])
	}
	agents, err := a.registry.List(ctx)
	if err != nil || len(agents) != 2 {
		t.Fatalf("agents after sync: %v %+v", err, agents)
	}

	// A broken source is rejected before anything is written.
	broken := filepath.Join(dir, "broken")
	writePack(t, broken, "9.9.9", standard)
	if err := os.Remove(filepath.Join(broken, "knowledge", "roles", "developer", "ROLE.md")); err != nil {
		t.Fatal(err)
	}
	selected, err := a.library.KnowledgeSource(ctx, knowledgemodel.Source{})
	if err != nil || selected.Root != root {
		t.Fatalf("selected source: %v %v", err, selected)
	}
	if _, _, err := a.library.SyncKnowledgeSource(ctx, knowledgemodel.Source{Root: broken}); !errors.Is(err, erp.KnowledgeFailed) {
		t.Fatalf("broken source: %v", err)
	}
	if kept, err := a.library.KnowledgeSource(ctx, knowledgemodel.Source{}); err != nil || kept.Root != root {
		t.Fatalf("a failed sync replaced the previous source: %v %v", err, kept)
	}
	if got := a.records(t); got["Developer"].Version != "1.1.0" || len(got) != len(after) {
		t.Fatalf("a failed sync changed roles: %+v", got)
	}

	// Everything survives a restart, and the same sync is still a no-op.
	a.close(t)
	a = open(t, database)
	defer a.close(t)
	restarted := a.records(t)
	if len(restarted) != len(after) || restarted["Developer"].Checksum != after["Developer"].Checksum || !restarted["Lead"].Retired {
		t.Fatalf("restart lost roles: %+v", restarted)
	}
	if noop := a.sync(t, root); noop.Added+noop.Updated+noop.Removed+noop.Retired != 0 {
		t.Fatalf("sync after restart: %+v", noop)
	}

	// The execution context uses the SQLite role text once; the role document
	// that the manifest also marks as bootstrap is not injected again.
	builder := runtime.NewContextBuilder(a.store, knowledge.BuildKnowledgeContext)
	profile := teamapi.Profile{
		ID:            "00000000-0000-4000-8000-000000000002",
		Name:          "Andrew",
		Username:      "andrew",
		Role:          "Developer",
		Harness:       team.HarnessClaude,
		KnowledgeRoot: root,
	}
	preview, err := builder.BuildExecutionContext(ctx, runtimeapi.ExecutionContextSource{Profile: profile})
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

	// Without a stored role the pack's role document remains the only source.
	profile.Role = "Reviewer"
	if _, err := a.store.Roles(ctx); err != nil {
		t.Fatal(err)
	}
	empty := runtime.NewContextBuilder(emptyRoles{a.store}, knowledge.BuildKnowledgeContext)
	fallback, err := empty.BuildExecutionContext(ctx, runtimeapi.ExecutionContextSource{Profile: profile})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(fallback.EffectiveInstructions, "Review the exact diff."); n != 1 {
		t.Fatalf("fallback role document injected %d times", n)
	}
}

// emptyRoles hides stored roles to exercise the manifest-only path.
type emptyRoles struct{ *sqlite.Store }

func (emptyRoles) Roles(context.Context) (map[string]string, error) { return map[string]string{}, nil }

// TestSyncRealEngineeringKnowledge imports the roles of an actual
// engineering-knowledge checkout. It is skipped unless AE_KNOWLEDGE_ROOT names one.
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
		if r, ok := roles[name]; !ok || r.Origin != team.RoleImported || r.Instructions == "" {
			t.Fatalf("role %s missing or empty: %+v", name, r)
		}
	}
	if again := a.sync(t, root); again.Added+again.Updated+again.Removed != 0 {
		t.Fatalf("second sync changed roles: %+v", again)
	}
}

// TestRealPackBootstrapSizeAndNoDuplicateRole measures the actual bootstrap
// context of every role in an engineering-knowledge checkout, for each
// supported language mix. Skipped unless AE_KNOWLEDGE_ROOT names one.
func TestRealPackBootstrapSizeAndNoDuplicateRole(t *testing.T) {
	root := os.Getenv("AE_KNOWLEDGE_ROOT")
	if root == "" {
		t.Skip("AE_KNOWLEDGE_ROOT is not set")
	}
	ctx := context.Background()
	a := open(t, filepath.Join(t.TempDir(), "ae.db"))
	defer a.close(t)
	a.sync(t, root)
	builder := runtime.NewContextBuilder(a.store, knowledge.BuildKnowledgeContext)
	for _, role := range []string{"Architect", "Developer", "Lead", "Reviewer"} {
		for _, languages := range [][]string{nil, {"go"}, {"go", "typescript"}} {
			profile := teamapi.Profile{
				ID:            "00000000-0000-4000-8000-0000000000b1",
				Name:          "X",
				Username:      "x",
				Role:          role,
				Harness:       team.HarnessClaude,
				KnowledgeRoot: root,
				Languages:     languages,
			}
			preview, err := builder.BuildExecutionContext(ctx, runtimeapi.ExecutionContextSource{Profile: profile})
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
