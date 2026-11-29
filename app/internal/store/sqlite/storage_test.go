package sqlite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestOpenMigratesOnceAndSetsPragmas(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nested", "v2.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var mode string
	var fk, v, durability int
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`PRAGMA synchronous`).Scan(&durability); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" || fk != 1 || v != LatestVersion() || v < 1 || durability != 2 {
		t.Fatalf("mode=%s fk=%d version=%d latest=%d synchronous=%d", mode, fk, v, LatestVersion(), durability)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("database mode = %v, want 0600", info.Mode())
	}
	db, err = Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if rows != LatestVersion() {
		t.Fatalf("migrations reapplied: %d rows", rows)
	}
	baks, err := filepath.Glob(path + ".v*.bak")
	if err != nil {
		t.Fatal(err)
	}
	if len(baks) != 0 {
		t.Fatalf("no snapshot expected when nothing migrates: %v", baks)
	}
}

func TestOpenWithConfigAppliesPoolAndBusyTimeout(t *testing.T) {
	config := Config{MaxOpenConns: 3, MaxIdleConns: 1, BusyTimeout: 2 * time.Second}
	db, err := OpenWithConfig(context.Background(), filepath.Join(t.TempDir(), "configured.db"), config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close configured database: %v", err)
		}
	}()
	if got := db.Stats().MaxOpenConnections; got != config.MaxOpenConns {
		t.Fatalf("max open connections = %d, want %d", got, config.MaxOpenConns)
	}
	var busyTimeout int
	if err := db.QueryRow("PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatal(err)
	}
	if busyTimeout != int(config.BusyTimeout.Milliseconds()) {
		t.Fatalf("busy timeout = %dms, want %dms", busyTimeout, config.BusyTimeout.Milliseconds())
	}
}

func TestOpenWithInvalidConfigFailsBeforeCreatingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.db")
	if _, err := OpenWithConfig(context.Background(), path, Config{MaxOpenConns: 1, MaxIdleConns: 2}); err == nil {
		t.Fatal("expected invalid config error")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("database unexpectedly exists: %v", err)
	}
	if err := (Config{MaxOpenConns: maxOpenConns + 1, MaxIdleConns: 0, BusyTimeout: time.Second}).validate(); err == nil {
		t.Fatal("expected excessive pool size to be rejected")
	}
}

func TestNewerSchemaIsRefused(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v2.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations(version, name, applied_at) VALUES (999, 'future', 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, path); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("want ErrNewerSchema, got %v", err)
	}
}

func TestForeignKeysEnforced(t *testing.T) {
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "v2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	if _, err := db.Exec(`INSERT INTO objectives(id, project_id, title, status, wake_budget, created_at, updated_at) VALUES ('o', 'missing', 't', 'active', 1, 'x', 'x')`); err == nil {
		t.Fatal("foreign key not enforced")
	}
}

func TestCoordinationRollsBackPanickingCallback(t *testing.T) {
	ctx := context.Background()
	db, err := OpenCoordination(ctx, filepath.Join(t.TempDir(), "tx.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close coordination store: %v", err)
		}
	})
	boom := errors.New("transaction test panic")
	func() {
		defer func() {
			if recovered := recover(); recovered != boom {
				t.Errorf("got panic %v, want %v", recovered, boom)
			}
		}()
		err := db.Transaction(ctx, func(tx store.Coordination) error {
			project := coordination.Project{ID: "project", Name: "fixture"}
			if err := tx.InsertProject(ctx, project, time.Now()); err != nil {
				return err
			}
			panic(boom)
		})
		t.Fatalf("callback returned instead of panicking: %v", err)
	}()
	if err := db.RequireProject(ctx, "project"); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("rolled-back project found or store unusable: %v", err)
	}
}
