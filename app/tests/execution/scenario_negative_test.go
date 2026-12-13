package execution_test

import (
	"testing"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/scenario"
)

func TestNegativeControlUndiscoverableStandardsStopTheExecution(t *testing.T) {
	sc, err := scenario.Load("round4-knowledge")
	if err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{
		Description: "The migration is reversible.",
		Title:       "Add a database migration",
		Knowledge:   roundKnowledge,
	})
	run := scenario.Queue(f, sc)
	f.Start(t)
	f.Wait(t, workflowapi.PhaseFailed)
	var codes []string
	for _, v := range run.Violations() {
		codes = append(codes, v.Detail)
	}
	if len(codes) == 0 {
		t.Fatal("standards that cannot be discovered must be reported, not silently skipped")
	}
}
