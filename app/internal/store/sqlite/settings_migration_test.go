package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestDesktopSettingsTypedPersistenceAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "settings.sqlite")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	coord := NewCoordination(db)

	initial, err := coord.DesktopSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Currency != "USD" || initial.BudgetCents != 0 {
		t.Fatalf("unexpected initial settings: %+v", initial)
	}

	want := configuration.DesktopSettings{BudgetCents: 1234, Currency: "USD", BudgetEnforcement: configuration.BudgetEnforcementHard, NativeProfile: configuration.NativeProfileLean, KnowledgeLoading: configuration.KnowledgeFullBootstrap}
	if err := coord.SaveDesktopSettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	// Importing must not overwrite existing persisted settings.
	if err := coord.SaveDesktopSettings(ctx, configuration.DesktopSettings{BudgetCents: 9999, Currency: "USD"}); err != nil {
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
	coord = NewCoordination(db)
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
	coord := NewCoordination(upgraded)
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
	coord := NewCoordination(db)

	sentinel := errors.New("simulated failure")
	err = coord.Transaction(ctx, func(tx store.Coordination) error {
		if err := tx.InsertProject(ctx, coordination.Project{ID: "p-tx", Name: "Tx Project"}, time.Now().UTC()); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
	if err := coord.RequireProject(ctx, "p-tx"); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("expected rolled back project to be missing, got %v", err)
	}
	// Note: Coordination.Transaction binds tx to s.queries, whereas Roles uses s.db directly;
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
