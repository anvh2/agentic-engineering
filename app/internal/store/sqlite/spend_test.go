package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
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
	const at = "'2026-12-02T00:00:00Z'"
	statements := []string{
		"INSERT INTO projects(id,name,created_at) VALUES ('p','P'," + at + ")",
		"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('o','p','O','ACTIVE',3," + at + "," + at + ")",
		"INSERT INTO participants(id,objective_id,username,agent,role,workdir,created_at,duty) VALUES ('dev','o','andrew','CLAUDE','Developer','/w'," + at + ",'ASSIGNEE')",
		"INSERT INTO sessions(id,participant_id,workdir,state,created_at) VALUES ('s','dev','/w','CLOSED'," + at + ")",
	}
	const turns = 700 // more than any page the application reads
	var values []string
	for i := 1; i <= turns; i++ {
		statements = append(statements, fmt.Sprintf(
			"INSERT INTO turns(id,session_id,seq,trigger,prompt,state,started_at) VALUES ('t%d','s',%d,'START','x','SUCCEEDED',%s)", i, i, at))
		switch {
		case i <= 600: // reported: $0.01 each
			values = append(values, fmt.Sprintf("('t%d','CLAUDE','m',3,'{}',%s,'provider_api_equivalent_estimate',0.01)", i, at))
		case i <= 650: // usage recorded without a cost (Codex)
			values = append(values, fmt.Sprintf("('t%d','CODEX','m',3,'{}',%s,'provider_api_equivalent_estimate',NULL)", i, at))
		} // the rest finished without recording any usage
	}
	statements = append(statements, "INSERT INTO usage_records(turn_id,provider,model,normalization_version,raw,created_at,cost_kind,cost_usd_estimate) VALUES "+strings.Join(values, ","))
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	got, err := NewCoordination(db).ObjectiveSpend(ctx, "o")
	if err != nil {
		t.Fatal(err)
	}
	if got.CostMicroUSD != 600*10_000 || got.ReportedRecords != 600 || got.UnreportedRecords != 50 ||
		got.TurnsWithoutUsage != 50 || got.TurnsCounted != turns {
		t.Fatalf("ObjectiveSpend = %+v", got)
	}
	empty, err := NewCoordination(db).ObjectiveSpend(ctx, "another")
	if err != nil || empty.TurnsCounted != 0 || empty.CostMicroUSD != 0 {
		t.Fatalf("another objective must see nothing: %+v %v", empty, err)
	}
}
