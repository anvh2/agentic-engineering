package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models/team"
)

// upgradeFrom021 writes a database as the previous build left it, runs seeds
// against it and opens it with the current migrations.
func upgradeFrom021(t *testing.T, seeds ...string) *sql.DB {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "upgrade021.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version > 21 {
			continue
		}
		// Migration 005 only runs on legacy JSON-only desktop databases.
		if m.version != 5 {
			if _, err := db.ExecContext(ctx, m.sql); err != nil {
				t.Fatalf("apply baseline migration %d: %v", m.version, err)
			}
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, '2026-12-01T00:00:00Z')", m.version, m.name); err != nil {
			t.Fatal(err)
		}
	}
	for _, seed := range seeds {
		if _, err := db.ExecContext(ctx, seed); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade from 021: %v", err)
	}
	t.Cleanup(func() {
		if err := upgraded.Close(); err != nil {
			t.Error(err)
		}
	})
	return upgraded
}

func TestBudgetUpgradeKeepsCents(t *testing.T) {
	db := upgradeFrom021(t,
		"INSERT INTO desktop_settings(id, approval, budget, budget_cents, currency) VALUES (1, 1, 12.34, 1234, 'USD')")
	got, err := NewCoordination(db).DesktopSettings(context.Background())
	if err != nil || got != (team.DesktopSettings{BudgetCents: 1234, Currency: "USD", BudgetEnforcement: team.BudgetEnforcementWarn, NativeProfile: team.NativeProfileNative, KnowledgeLoading: team.KnowledgeManifestFirst, PersistentSessions: team.PersistentSessionsOff}) {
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
	got, err := NewCoordination(db).DesktopSettings(context.Background())
	if err != nil || got.BudgetEnforcement != team.BudgetEnforcementWarn || got.BudgetCents != 500 {
		t.Fatalf("an upgraded database must keep warning-only behaviour: %+v, %v", got, err)
	}
	if _, err := db.Exec("UPDATE desktop_settings SET budget_enforcement = 'STRICT'"); err == nil {
		t.Fatal("an unknown enforcement mode must be refused by the schema")
	}
}
