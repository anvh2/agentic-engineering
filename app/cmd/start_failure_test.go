package cmd

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	_ "modernc.org/sqlite"
)

// A start failure the Owner can act on is named, instead of the generic
// "issue execution failed".
func TestStartFailuresTellTheOwnerWhatToDo(t *testing.T) {
	cfg := config.Config{ShutdownTimeout: 5 * time.Second, ACPIdle: time.Minute, SQLiteMaxOpenConns: 8, SQLiteMaxIdleConns: 2,
		EventBatchSize: 64, EventCapacity: 1024, EventFlushInterval: time.Second}
	start := func(t *testing.T, cfg config.Config) error {
		app := newTestApplication(t, func(ctx context.Context) (*issueRuntime, error) {
			return startIssues(ctx, cfg, logr.Discard(), &nativeTeam{})
		})
		app.start(context.Background())
		_, err := app.readyTeam()
		return err
	}
	t.Run("database from a newer Antra", func(t *testing.T) {
		cfg := cfg
		cfg.DataDir = t.TempDir()
		db, err := sql.Open("sqlite", "file:"+filepath.Join(cfg.DataDir, "collaboration.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL, checksum TEXT);
			INSERT INTO schema_migrations VALUES (9999,'9999_future.sql','x','y')`); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		if err := start(t, cfg); !errors.Is(err, erp.AppNewerDatabase) {
			t.Fatalf("start failure = %v, want %v", err, erp.AppNewerDatabase)
		}
	})
	t.Run("second instance", func(t *testing.T) {
		cfg := cfg
		cfg.DataDir = t.TempDir()
		held, err := agent.OpenLease(filepath.Join(cfg.DataDir, "runtime.lock"))
		if err != nil {
			t.Fatal(err)
		}
		defer held.Close()
		if err := start(t, cfg); !errors.Is(err, erp.AppAlreadyRunning) {
			t.Fatalf("start failure = %v, want %v", err, erp.AppAlreadyRunning)
		}
	})
	t.Run("any other cause", func(t *testing.T) {
		if got := startFailure(errors.New("disk full")); got != erp.IssueExecutionFailed {
			t.Fatalf("startFailure = %v", got)
		}
	})
}

func TestTheLogFileIsPrivateAndCapped(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	file, path, err := openLogFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(make([]byte, maxLogBytes+1)); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("log file mode = %v, %v", info, err)
	}
	file, _, err = openLogFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if info, err := os.Stat(path); err != nil || info.Size() != 0 {
		t.Fatalf("a log over the cap was not rotated: %v %v", info, err)
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("the previous log was not kept: %v", err)
	}
}
