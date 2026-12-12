package sqlite

import (
	"context"
	"database/sql"
	"testing"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
)

// upgradeFrom021 upgrades a version 21 database; see upgradeFrom.
func upgradeFrom021(t *testing.T, seeds ...string) *sql.DB {
	t.Helper()
	return upgradeFrom(t, 21, seeds...)
}

func TestBudgetUpgradeKeepsCents(t *testing.T) {
	db := upgradeFrom021(t,
		"INSERT INTO desktop_settings(id, approval, budget, budget_cents, currency) VALUES (1, 1, 12.34, 1234, 'USD')")
	got, err := NewCoordination(db).DesktopSettings(context.Background())
	if err != nil || got != (configuration.DesktopSettings{BudgetCents: 1234, Currency: "USD", BudgetEnforcement: configuration.BudgetEnforcementWarn, NativeProfile: configuration.NativeProfileNative, KnowledgeLoading: configuration.KnowledgeManifestFirst}) {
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
	if err != nil || got.BudgetEnforcement != configuration.BudgetEnforcementWarn || got.BudgetCents != 500 {
		t.Fatalf("an upgraded database must keep warning-only behaviour: %+v, %v", got, err)
	}
	if _, err := db.Exec("UPDATE desktop_settings SET budget_enforcement = 'STRICT'"); err == nil {
		t.Fatal("an unknown enforcement mode must be refused by the schema")
	}
}
