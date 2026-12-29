package cli

import (
	"slices"
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestOnlyALeadHasAReviewedChangeVerifiedAndOnlyAFindingWakesTheOrchestration(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	if code, _, _ := h.run(t, leadAgent, "issue", "integrate", "AEP-1"); code != ExitConflict {
		t.Fatalf("integrating what was not reviewed = %d, want a conflict", code)
	}
	reviewed := models.Execution{ID: 201, IssueID: 1, Phase: models.ExecutionPhaseInReview, Metadata: models.ExecutionMetadata{Verdict: models.ReviewVerdictApproved}}
	h.runs.mu.Lock()
	h.runs.byIssue[1] = executionapi.Execution{Execution: reviewed}
	h.runs.mu.Unlock()
	if code, _, _ := h.run(t, projectAgent, "issue", "integrate", "AEP-1"); code != ExitUnauthorized {
		t.Fatalf("a Developer integrating = %d", code)
	}
	code, stdout, stderr := h.run(t, leadAgent, "issue", "integrate", "AEP-1")
	if code != 0 || !strings.Contains(stdout, "is not integrated") || !strings.Contains(stdout, "antra main: not found") {
		t.Fatalf("a change that is not in the branch = %d, %q %q", code, stdout, stderr)
	}
	if notified, _ := h.backend.snapshot(); len(notified) != 0 {
		t.Fatalf("a change that was not found notified %v", notified)
	}
	code, stdout, stderr = h.run(t, leadAgent, "issue", "integrate", "AEP-1", "--commit", "abc123")
	if code != 0 || !strings.Contains(stdout, "AEP-1 is integrated") || !strings.Contains(stdout, "abc123") {
		t.Fatalf("integrate = %d, %q %q", code, stdout, stderr)
	}
	if notified, _ := h.backend.snapshot(); !slices.Equal(notified, []int64{1}) {
		t.Fatalf("notified %v, want the issue", notified)
	}
}
