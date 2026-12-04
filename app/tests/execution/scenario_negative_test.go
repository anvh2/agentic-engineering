package execution_test

import (
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/scenario"
)

// These controls break the delivered context through fixture options, never by
// changing production code, and require the scenario to notice.

func TestNegativeControlMissingAcceptanceCriteriaStopsTheExecution(t *testing.T) {
	sc, err := scenario.Load("round1-simple")
	if err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{Criteria: ""})
	run := scenario.Queue(f, sc)
	f.Start(t)
	f.Wait(t, issues.PhaseFailed)
	var found bool
	for _, v := range run.Violations() {
		if v.Fatal() {
			found = true
		}
	}
	if !found {
		t.Fatalf("a developer that never received acceptance criteria must report missing context: %+v", run.Records())
	}
}

func TestNegativeControlUndiscoverableStandardsStopTheExecution(t *testing.T) {
	sc, err := scenario.Load("round4-knowledge")
	if err != nil {
		t.Fatal(err)
	}
	// No Go language on the agents: the Go standard is not applicable, so it is not offered.
	f := execfixture.New(t, execfixture.Options{Criteria: "The migration is reversible.", Title: "Add a database migration",
		Knowledge: roundKnowledge})
	run := scenario.Queue(f, sc)
	f.Start(t)
	f.Wait(t, issues.PhaseFailed)
	var codes []string
	for _, v := range run.Violations() {
		codes = append(codes, v.Detail)
	}
	if len(codes) == 0 {
		t.Fatal("standards that cannot be discovered must be reported, not silently skipped")
	}
}
