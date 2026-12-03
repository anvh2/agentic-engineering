package execution_test

import (
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// A criterion that needs two checks is established by two entries with the same
// id, each citing a command the reviewer really ran. The first native N01 run
// failed on exactly this report shape.
func TestRepeatedCriterionEntriesEstablishTheApprovalWithoutAFollowUp(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: "Both files are updated.\nBackend tests pass and the race detector is clean."})
	kind := kindOf(f.Harnesses.ReviewerHarness)
	events := append(agentmock.CommandEvents(kind, 1, "go test ./...", true), agentmock.CommandEvents(kind, 3, "go test -race ./...", true)...)
	report := `[
		{"id":"AC-1","status":"PASSED","evidence":"Inspected the submitted snapshot."},
		{"id":"AC-2","status":"PASSED","evidence":"unit tests passed","command":"go test ./..."},
		{"id":"AC-2","status":"PASSED","evidence":"race detector clean","command":"go test -race ./..."}]`
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, report, events))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	if len(view.Runs) != 2 {
		t.Fatalf("a complete approval needs no follow-up turn: %d runs", len(view.Runs))
	}
	for _, r := range view.Verification {
		if r.Status != "PASSED" {
			t.Fatalf("every criterion must be established: %+v", view.Verification)
		}
	}
}
