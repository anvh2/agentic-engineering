package execution_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// efficiencyRow is one scenario's measured context against the counterfactual
// strategy that resends the bootstrap on every turn and injects every
// discoverable document body. Bytes are exact; tokens are (bytes+3)/4, an
// estimate and not a provider count. It is a measurement, not a saving claim.
type efficiencyRow struct {
	Scenario          string `json:"scenario"`
	Turns             int    `json:"turns"`
	NewSessions       int    `json:"newSessions"`
	ProductionBytes   int    `json:"productionBytes"`
	CounterfactualMin int    `json:"counterfactualBytes"`
	ProductionTokens  int    `json:"productionEstimatedTokens"`
	CounterfactualTok int    `json:"counterfactualEstimatedTokens"`
	KnowledgeReads    int    `json:"knowledgeReads"`
}

func measure(t *testing.T, name string, options execfixture.Options, documents int) efficiencyRow {
	t.Helper()
	f, run := runScenario(t, name, options, issues.PhaseInReview)
	requireNoViolations(t, run)
	row := efficiencyRow{Scenario: name}
	bootstrap := map[string]int{}
	records := run.Records()
	for _, rec := range records {
		if len(rec.Instructions) > bootstrap[rec.Duty] {
			bootstrap[rec.Duty] = len(rec.Instructions)
		}
	}
	allBodies := 0
	for _, d := range options.Knowledge {
		allBodies += len(d.Body)
	}
	for _, rec := range records {
		row.Turns++
		production := len(rec.Prompt) + len(rec.Instructions)
		if rec.NewSession {
			row.NewSessions++
		}
		row.ProductionBytes += production
		row.CounterfactualMin += len(rec.Prompt) + bootstrap[rec.Duty] + allBodies
	}
	for _, r := range f.View(t).Runs {
		row.KnowledgeReads += r.Context.KnowledgeReads
	}
	row.ProductionTokens, row.CounterfactualTok = (row.ProductionBytes+3)/4, (row.CounterfactualMin+3)/4
	return row
}

func TestRound8ContextEfficiencyIsMeasuredAndNotRegressed(t *testing.T) {
	rows := []efficiencyRow{
		measure(t, "round2-revision", execfixture.Options{Criteria: testCriteria}, 0),
		measure(t, "round4-knowledge", execfixture.Options{
			Criteria: "The migration is reversible.", Title: "Add a database migration for the user service",
			Description: "Go service change.", Languages: []string{"go"}, Knowledge: roundKnowledge,
		}, len(roundKnowledge)),
	}
	for _, r := range rows {
		t.Logf("%s: %d turns (%d new sessions), delivered %d bytes (~%d tokens) vs resend-everything %d bytes (~%d tokens), %d knowledge reads",
			r.Scenario, r.Turns, r.NewSessions, r.ProductionBytes, r.ProductionTokens, r.CounterfactualMin, r.CounterfactualTok, r.KnowledgeReads)
		if r.ProductionBytes <= 0 || r.ProductionBytes >= r.CounterfactualMin {
			t.Errorf("%s: delivered context must be measurably below the resend-everything counterfactual: %+v", r.Scenario, r)
		}
	}
	if out := os.Getenv("AE_CONTEXT_MEASUREMENTS"); out != "" {
		raw, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
