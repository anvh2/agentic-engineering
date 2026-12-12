package sqlite

import (
	"context"
	"testing"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
)

func TestSettingsMigrationCarriesBudgetPathsAndSelection(t *testing.T) {
	db := upgradeFrom(t, 43,
		`INSERT INTO desktop_settings(id, budget_cents, currency, budget_enforcement, native_profile, knowledge_loading, persistent_sessions)
			VALUES (1, 2500, 'USD', 'HARD', 'LEAN', 'FULL_BOOTSTRAP', 'ON')`,
		`INSERT INTO harness_settings(harness, executable_path) VALUES ('Claude', '/opt/claude'), ('Codex', '')`,
		`INSERT INTO desktop_preferences(name, value) VALUES ('SELECTED_PROJECT', 'project-1')`,
		`INSERT INTO desktop_imports(source, imported_at) VALUES ('WORKING_TEAM', '2026-12-01T00:00:00Z')`)
	ctx := context.Background()
	store := NewCoordination(db)

	got, err := store.DesktopSettings(ctx)
	want := configuration.DesktopSettings{BudgetCents: 2500, Currency: "USD", BudgetEnforcement: "HARD", NativeProfile: "LEAN", KnowledgeLoading: "FULL_BOOTSTRAP"}
	if err != nil || got != want {
		t.Fatalf("settings = %+v, %v; want %+v", got, err, want)
	}
	paths, err := store.HarnessPaths(ctx)
	if err != nil || len(paths) != 2 || paths["Claude"] != "/opt/claude" || paths["Codex"] != "" {
		t.Fatalf("paths = %v, %v", paths, err)
	}
	if selected, err := store.SelectedProject(ctx); err != nil || selected != "project-1" {
		t.Fatalf("selected = %q, %v", selected, err)
	}
	for _, retired := range []string{"desktop_settings", "desktop_preferences", "harness_settings", "desktop_imports"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, retired).Scan(&n); err != nil || n != 0 {
			t.Errorf("table %s still exists (%d), %v", retired, n, err)
		}
	}
}

func TestSettingsClosedKeySetAndValues(t *testing.T) {
	db := upgradeFrom(t, 44)
	for _, statement := range []string{
		`INSERT INTO settings(key, value, updated_at) VALUES ('unknown', 'x', 'now')`,
		`INSERT INTO settings(key, value, updated_at) VALUES ('budget_cents', '-1', 'now')`,
		`INSERT INTO settings(key, value, updated_at) VALUES ('budget_enforcement', 'STRICT', 'now')`,
		`INSERT INTO settings(key, value, updated_at) VALUES ('native_profile', 'MINIMAL', 'now')`,
		`INSERT INTO settings(key, value, updated_at) VALUES ('knowledge_loading', 'ALL', 'now')`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Errorf("accepted: %s", statement)
		}
	}
	store := NewCoordination(db)
	if got, err := store.DesktopSettings(context.Background()); err != nil || got != configuration.DefaultDesktopSettings() {
		t.Fatalf("defaults = %+v, %v", got, err)
	}
}

func TestProjectsMigrationAbsorbsWorkingProjects(t *testing.T) {
	db := upgradeFrom(t, 43,
		`INSERT INTO projects(id, name, description, created_at) VALUES ('p1', 'One', 'first', '2026-12-01T00:00:00Z'), ('p2', 'Two', '', '2026-12-01T00:00:00Z')`,
		`INSERT INTO repositories(id, canonical_id, name, local_path, created_at) VALUES ('r1', '/repo/one', 'one', '/repo/one', '2026-12-01T00:00:00Z')`,
		`INSERT INTO project_repositories(project_id, repository_id, created_at) VALUES ('p1', 'r1', '2026-12-01T00:00:00Z')`,
		`INSERT INTO working_projects(project_id, default_repository_id, knowledge, issue_prefix, profile, sources, tools, environments, delivery_policy, delivery_dependencies)
			VALUES ('p1', 'r1', '{"a":"b"}', 'ONE', '{"application":"x"}', '{"root":["r1"]}', '{"git":{"enabled":true,"notes":""}}', '[{"name":"dev"}]', 'LOCAL_COMMITS', '[]')`)
	store := NewCoordination(db)
	projects, err := store.WorkingProjects(context.Background())
	if err != nil || len(projects) != 2 {
		t.Fatalf("projects = %+v, %v", projects, err)
	}
	one, two := projects[0], projects[1]
	if one.ID != "p1" || one.DefaultRepository != "r1" || one.IssuePrefix != "ONE" || one.Knowledge["a"] != "b" ||
		one.Profile.Application != "x" || one.DeliveryPolicy != "LOCAL_COMMITS" || len(one.Repositories) != 1 || len(one.Environments) != 1 {
		t.Fatalf("project one = %+v", one)
	}
	if two.IssuePrefix != "" || two.DeliveryPolicy != "KEEP_ISOLATED" || two.DefaultRepository != "" {
		t.Fatalf("project without configuration = %+v", two)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'working_projects'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("working_projects remains (%d), %v", n, err)
	}
	var violations int
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		violations++
	}
	rows.Close()
	if violations != 0 {
		t.Fatalf("%d foreign key violations", violations)
	}
}
