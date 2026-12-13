package workflow

import (
	"strings"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

// Findings come from stored reviews: the latest request for changes, bounded,
// with unparsed verification text. An approval after it is not a finding.
func TestLatestFindingsReadTheLatestRequestForChanges(t *testing.T) {
	reviews := []collaborationapi.Review{
		{Verdict: collmodel.VerdictChangesRequested, Summary: "old finding"},
		{
			Verdict:      collmodel.VerdictChangesRequested,
			Summary:      strings.Repeat("x", 5000),
			Verification: `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt keeps v1"},{"id":"AC-2","status":"PASSED"}]`,
		},
		{Verdict: collmodel.VerdictApproved, Summary: "looks good"},
	}
	got := latestFindings(reviews)
	if strings.Contains(got, "old finding") || strings.Contains(got, "looks good") || !strings.Contains(got, reviews[1].Verification) {
		t.Fatalf("findings = %q", got)
	}

	if latestFindings(nil) != "" || latestFindings(reviews[2:]) != "" {
		t.Fatal("no request for changes, no findings")
	}
}
