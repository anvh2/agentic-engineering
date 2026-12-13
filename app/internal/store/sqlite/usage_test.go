package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

// The budget compares the whole recorded history of an objective. A page limit
// on turns would silently drop everything older than the page.
func TestObjectiveSpendAggregatesTheWholeHistoryWithoutAPageLimit(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "spend.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	seedExecution(t, db, "spend")
	exec(t, db, "UPDATE executions SET generation = 'o'")
	const at = "'2026-12-02T00:00:00Z'"
	statements := []string{
		"INSERT INTO execution_participants(id,execution_id,generation,username,agent,role,workdir,created_at,duty) SELECT 'dev',id,'o','andrew','CLAUDE','Developer','/w'," + at + ",'ASSIGNEE' FROM executions",
		"INSERT INTO execution_sessions(id,participant_id,workdir,state,created_at) VALUES ('s','dev','/w','CLOSED'," + at + ")",
	}
	const turns = 700 // more than any page the application reads
	var values []string
	for i := 1; i <= turns; i++ {
		statements = append(statements, fmt.Sprintf(
			"INSERT INTO execution_turns(id,session_id,seq,trigger,prompt,state,started_at) VALUES ('t%d','s',%d,'START','x','SUCCEEDED',%s)", i, i, at))
		switch {
		case i <= 600: // reported: $0.01 each
			values = append(values, fmt.Sprintf("('t%d','CLAUDE','m',3,'{}',%s,'provider_api_equivalent_estimate',0.01)", i, at))
		case i <= 650: // usage recorded without a cost (Codex)
			values = append(values, fmt.Sprintf("('t%d','CODEX','m',3,'{}',%s,'provider_api_equivalent_estimate',NULL)", i, at))
		} // the rest finished without recording any usage
	}
	statements = append(statements, "INSERT INTO usage(turn_id,provider,model,normalization_version,raw,created_at,cost_kind,cost_usd_estimate) VALUES "+strings.Join(values, ","))
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	got, err := NewStore(db).ObjectiveSpend(ctx, "o")
	if err != nil {
		t.Fatal(err)
	}
	if got.CostMicroUSD != 600*10_000 || got.ReportedRecords != 600 || got.UnreportedRecords != 50 ||
		got.TurnsWithoutUsage != 50 || got.TurnsCounted != turns {
		t.Fatalf("ObjectiveSpend = %+v", got)
	}
	empty, err := NewStore(db).ObjectiveSpend(ctx, "another")
	if err != nil || empty.TurnsCounted != 0 || empty.CostMicroUSD != 0 {
		t.Fatalf("another objective must see nothing: %+v %v", empty, err)
	}
}

// A turn keeps the first report for one model, and a counter the provider did
// not report stays unknown.
func TestInsertUsageKeepsTheFirstReportOfATurn(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "usage.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	seedExecution(t, db, "usage")
	const at = "'2026-12-02T00:00:00Z'"
	exec(t, db, "INSERT INTO execution_participants(id,execution_id,generation,username,agent,role,workdir,created_at,duty) SELECT 'dev',id,'o','andrew','CLAUDE','Developer','/w',"+at+",'ASSIGNEE' FROM executions")
	exec(t, db, "INSERT INTO execution_sessions(id,participant_id,workdir,state,created_at) VALUES ('s','dev','/w','CLOSED',"+at+")")
	exec(t, db, "INSERT INTO execution_turns(id,session_id,seq,trigger,prompt,state,started_at) VALUES ('t1','s',1,'START','x','SUCCEEDED',"+at+")")

	store := NewStore(db)
	input := int64(7)
	turnID := "t1"
	report := observability.Usage{
		TurnID:               &turnID,
		NormalizationVersion: 3,
		Raw:                  "{}",
		Coverage:             observability.UsageCoverageComplete,
		CreatedAt:            time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano),
	}
	report.Provider, report.Model, report.UncachedInput, report.CostKind = "CLAUDE", "m", &input, "unknown"
	if err := store.InsertUsage(ctx, report); err != nil {
		t.Fatal(err)
	}
	later := int64(99)
	report.UncachedInput = &later
	if err := store.InsertUsage(ctx, report); err != nil {
		t.Fatalf("a repeated report must be ignored: %v", err)
	}
	got, err := store.turnUsage(ctx, []runtimeapi.TurnSummary{{TurnID: "t1"}})
	if err != nil {
		t.Fatal(err)
	}
	rows := got["t1"]
	if len(rows) != 1 || rows[0].UncachedInput == nil || *rows[0].UncachedInput != input ||
		rows[0].Output != nil || rows[0].CostUSD != nil || rows[0].Coverage != observability.UsageCoverageComplete {
		t.Fatalf("usage = %+v", rows)
	}
}
