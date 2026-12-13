package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	_ "modernc.org/sqlite"
)

func TestDesktopSettingsTypedPersistenceAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "settings.sqlite")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	coord := NewStore(db)

	initial, err := coord.DesktopSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Currency != "USD" || initial.BudgetCents != 0 {
		t.Fatalf("unexpected initial settings: %+v", initial)
	}

	want := configuration.DesktopSettings{
		BudgetCents:       1234,
		Currency:          "USD",
		BudgetEnforcement: configuration.BudgetEnforcementHard,
		NativeProfile:     configuration.NativeProfileLean,
		KnowledgeLoading:  configuration.KnowledgeFullBootstrap,
	}
	if err := coord.SaveDesktopSettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	coord = NewStore(db)
	got, err := coord.DesktopSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("restored settings = %+v, want %+v", got, want)
	}
}

func TestUpgradeFromVersion011ToLatest(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "upgrade011.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version > 11 {
			continue
		}
		if m.version == 5 {
			// Migration 005 only runs on legacy JSON-only desktop databases.
			if _, err := db.ExecContext(ctx, "INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, '2026-11-28T00:00:00Z')", m.version, m.name); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if _, err := db.ExecContext(ctx, m.sql); err != nil {
			t.Fatalf("apply baseline migration %d: %v", m.version, err)
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, '2026-11-28T00:00:00Z')", m.version, m.name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO projects(id, name, created_at) VALUES ('p1', 'Project One', '2026-11-28T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO working_projects(project_id, knowledge) VALUES ('p1', '{}')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade from 011: %v", err)
	}
	defer func() {
		if err := upgraded.Close(); err != nil {
			t.Error(err)
		}
	}()
	var version int
	if err := upgraded.QueryRowContext(ctx, "SELECT MAX(version) FROM schema_migrations").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != LatestVersion() {
		t.Fatalf("upgraded version = %d, want %d", version, LatestVersion())
	}
	coord := NewStore(upgraded)
	projects, err := coord.WorkingProjects(ctx)
	if err != nil || len(projects) != 1 || projects[0].ID != "p1" {
		t.Fatalf("projects after upgrade = %+v, err = %v", projects, err)
	}
}

func TestTransactionRollbackOnMultiEntityFailure(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "tx.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	coord := NewStore(db)

	seedExecution(t, db, seededParticipant.ExecutionUID)
	sentinel := errors.New("simulated failure")
	err = coord.Transaction(ctx, func(tx store.Tx) error {
		if err := tx.InsertParticipant(ctx, seededParticipant, time.Now().UTC()); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
	if _, err := coord.GetParticipantRecord(ctx, seededParticipant.ID); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("expected rolled back participant to be missing, got %v", err)
	}
	// Note: Store.Transaction binds tx to s.queries, whereas Roles uses s.db directly;
	// verify SaveWorkingProjects rolls back atomically on invalid default repository.
	badProject := projectmodel.Project{
		ID:                "p-bad",
		Name:              "Bad Project",
		DefaultRepository: "nonexistent-repo",
		Repositories:      []projectmodel.Repository{{ID: "r1", Name: "repo", Path: t.TempDir()}},
	}
	if err := coord.SaveWorkingProjects(ctx, []projectmodel.Project{badProject}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("expected ErrStale for invalid default repository, got %v", err)
	}
	projects, err := coord.WorkingProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 0 {
		t.Fatalf("failed project save must roll back, got %+v", projects)
	}
}

// upgradeFrom021 upgrades a version 21 database; see upgradeFrom.
func upgradeFrom021(t *testing.T, seeds ...string) *sql.DB {
	t.Helper()
	return upgradeFrom(t, 21, seeds...)
}

func TestBudgetUpgradeKeepsCents(t *testing.T) {
	db := upgradeFrom021(t,
		"INSERT INTO desktop_settings(id, approval, budget, budget_cents, currency) VALUES (1, 1, 12.34, 1234, 'USD')")
	got, err := NewStore(db).DesktopSettings(context.Background())
	if err != nil || got != (configuration.DesktopSettings{
		BudgetCents:       1234,
		Currency:          "USD",
		BudgetEnforcement: configuration.BudgetEnforcementWarn,
		NativeProfile:     configuration.NativeProfileNative,
		KnowledgeLoading:  configuration.KnowledgeManifestFirst,
	}) {
		t.Fatalf("upgraded budget = %+v, %v", got, err)
	}
	var columns int
	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('desktop_settings') WHERE name IN ('approval', 'budget')").Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if columns != 0 {
		t.Fatal("the duplicate budget and approval columns remain")
	}
}

func TestExecutionRequestIDIsUnique(t *testing.T) {
	db := upgradeFrom021(t,
		"INSERT INTO issues(uid,created_at,updated_at,record) VALUES ('issue','2026-12-01T00:00:00Z','2026-12-01T00:00:00Z','{}')",
		"INSERT INTO executions(uid,issue_id,phase,version,checkpoint,created_at,updated_at) VALUES ('e',1,'FAILED',1,'{}','2026-12-01T00:00:00Z','2026-12-01T00:00:00Z')",
		"INSERT INTO execution_attempts(execution_id,number,status,started_at,updated_at) VALUES (1,1,'FAILED','2026-12-01T00:00:00Z','2026-12-01T00:00:00Z')")
	insert := func(number int, request any) error {
		_, err := db.Exec(`INSERT INTO execution_attempts(execution_id,number,status,request_id,started_at,updated_at)
			VALUES (1,?,'FAILED',?,'2026-12-01T00:00:00Z','2026-12-01T00:00:00Z')`, number, request)
		return err
	}
	if err := insert(2, nil); err != nil {
		t.Fatalf("attempts without a request ID must coexist: %v", err)
	}
	if err := insert(3, "request-1"); err != nil {
		t.Fatal(err)
	}
	if err := insert(4, "request-1"); err == nil {
		t.Fatal("a request ID began a second attempt")
	}
}

func TestBudgetEnforcementDefaultsToWarnAndRejectsUnknownModes(t *testing.T) {
	db := upgradeFrom021(t,
		"INSERT INTO desktop_settings(id, approval, budget, budget_cents, currency) VALUES (1, 1, 5, 500, 'USD')")
	got, err := NewStore(db).DesktopSettings(context.Background())
	if err != nil || got.BudgetEnforcement != configuration.BudgetEnforcementWarn || got.BudgetCents != 500 {
		t.Fatalf("an upgraded database must keep warning-only behaviour: %+v, %v", got, err)
	}
	if _, err := db.Exec("UPDATE desktop_settings SET budget_enforcement = 'STRICT'"); err == nil {
		t.Fatal("an unknown enforcement mode must be refused by the schema")
	}
}

func TestSettingsMigrationCarriesBudgetPathsAndSelection(t *testing.T) {
	db := upgradeFrom(t, 43,
		`INSERT INTO projects(id, name, created_at) VALUES ('project-1', 'P', '2026-12-01T00:00:00Z')`,
		`INSERT INTO desktop_settings(id, budget_cents, currency, budget_enforcement, native_profile, knowledge_loading, persistent_sessions)
			VALUES (1, 2500, 'USD', 'HARD', 'LEAN', 'FULL_BOOTSTRAP', 'ON')`,
		`INSERT INTO harness_settings(harness, executable_path) VALUES ('Claude', '/opt/claude'), ('Codex', '')`,
		`INSERT INTO desktop_preferences(name, value) VALUES ('SELECTED_PROJECT', 'project-1')`,
		`INSERT INTO desktop_imports(source, imported_at) VALUES ('WORKING_TEAM', '2026-12-01T00:00:00Z')`)
	ctx := context.Background()
	repo := NewStore(db)

	got, err := repo.DesktopSettings(ctx)
	want := configuration.DesktopSettings{
		BudgetCents:       2500,
		Currency:          "USD",
		BudgetEnforcement: configuration.BudgetEnforcementHard,
		NativeProfile:     configuration.NativeProfileLean,
		KnowledgeLoading:  configuration.KnowledgeFullBootstrap,
	}
	if err != nil || got.BudgetCents != want.BudgetCents || got.BudgetEnforcement != want.BudgetEnforcement ||
		got.NativeProfile != want.NativeProfile || got.KnowledgeLoading != want.KnowledgeLoading || got.Currency != want.Currency {
		t.Fatalf("settings = %+v, %v; want %+v", got, err, want)
	}
	paths, err := repo.HarnessPaths(ctx)
	if err != nil || len(paths) != 2 || paths["CLAUDE"] != "/opt/claude" || paths["CODEX"] != "" {
		t.Fatalf("paths = %v, %v", paths, err)
	}
	if selected, err := repo.SelectedProject(ctx); err != nil || selected != "project-1" {
		t.Fatalf("selected = %q, %v", selected, err)
	}
	for _, retired := range []string{"desktop_preferences", "desktop_imports", "settings"} {
		if n := count(t, db, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, retired); n != 0 {
			t.Errorf("table %s still exists", retired)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM pragma_table_info('desktop_settings') WHERE name IN ('currency', 'persistent_sessions')`); n != 0 {
		t.Errorf("desktop_settings still has %d unused columns", n)
	}
}

// A selection saved before any setting was, a selection of every project and a
// selection of a project that no longer exists carry over as "every project".
func TestSettingsMigrationKeepsOnlyARealSelection(t *testing.T) {
	for _, value := range []string{"all", "gone"} {
		db := upgradeFrom(t, 43, `INSERT INTO desktop_preferences(name, value) VALUES ('SELECTED_PROJECT', '`+value+`')`)
		repo := NewStore(db)
		ctx := context.Background()
		if selected, err := repo.SelectedProject(ctx); err != nil || selected != "" {
			t.Errorf("selection %q carried over as %q, %v", value, selected, err)
		}
		if got, err := repo.DesktopSettings(ctx); err != nil || got != configuration.DefaultDesktopSettings() {
			t.Errorf("settings = %+v, %v; want the defaults", got, err)
		}
	}
}

func TestSavingSettingsKeepsTheSelectionAndTheSelectionKeepsTheSettings(t *testing.T) {
	ctx := context.Background()
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "selection.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.db.ExecContext(ctx, `INSERT INTO projects(id, name, created_at) VALUES ('project-1', 'P', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSelectedProject(ctx, "project-1"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesktopSettings(ctx, configuration.DesktopSettings{BudgetCents: 700}); err != nil {
		t.Fatal(err)
	}
	if selected, err := db.SelectedProject(ctx); err != nil || selected != "project-1" {
		t.Fatalf("saving settings changed the selection to %q, %v", selected, err)
	}
	if err := db.SaveSelectedProject(ctx, "all"); err != nil {
		t.Fatal(err)
	}
	got, err := db.DesktopSettings(ctx)
	if err != nil || got.BudgetCents != 700 || got.SelectedProjectID != nil {
		t.Fatalf("settings after selecting every project = %+v, %v", got, err)
	}
}

func TestSettingsRefuseUnknownValues(t *testing.T) {
	db := upgradeFrom(t, 44)
	for _, statement := range []string{
		`INSERT INTO desktop_settings(id) VALUES (2)`,
		`UPDATE desktop_settings SET budget_cents = -1`,
		`UPDATE desktop_settings SET budget_enforcement = 'STRICT'`,
		`UPDATE desktop_settings SET native_profile = 'MINIMAL'`,
		`UPDATE desktop_settings SET knowledge_loading = 'ALL'`,
		`UPDATE desktop_settings SET selected_project_id = 'missing'`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Errorf("accepted: %s", statement)
		}
	}
}

// A saved path replaces the one of the same harness and leaves the others.
func TestHarnessPathsAreSavedPerHarness(t *testing.T) {
	ctx := context.Background()
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "paths.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.SaveHarnessPaths(ctx, map[string]string{"CLAUDE": "/bin/claude", "CODEX": "/bin/codex"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveHarnessPaths(ctx, map[string]string{"CLAUDE": "/opt/claude"}); err != nil {
		t.Fatal(err)
	}
	paths, err := db.HarnessPaths(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || paths["CLAUDE"] != "/opt/claude" || paths["CODEX"] != "/bin/codex" {
		t.Fatalf("harness paths = %v", paths)
	}
}
