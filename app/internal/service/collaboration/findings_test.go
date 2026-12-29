package collaboration

import (
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestValidateFindings(t *testing.T) {
	open := models.ReviewFinding{ID: "REV-1", Severity: models.FindingBlocking, Status: models.FindingOpen, Location: "x.go:10", Description: "Data race", Evidence: "Race output"}
	resolved := open
	resolved.Status, resolved.Evidence = models.FindingResolved, "Race test passed after synchronization"
	downgraded := open
	downgraded.Severity = models.FindingNonBlocking
	invalid := open
	invalid.Evidence = ""
	for _, tc := range []struct {
		name      string
		verdict   models.ReviewVerdict
		previous  []models.ReviewFinding
		current   []models.ReviewFinding
		wantError bool
	}{
		{name: "legacy approval", verdict: models.ReviewVerdictApproved},
		{name: "new blocker", verdict: models.ReviewVerdictChangesRequested, current: []models.ReviewFinding{open}},
		{name: "approve open blocker", verdict: models.ReviewVerdictApproved, current: []models.ReviewFinding{open}, wantError: true},
		{name: "retain blocker", verdict: models.ReviewVerdictChangesRequested, previous: []models.ReviewFinding{open}, current: []models.ReviewFinding{open}},
		{name: "resolve blocker", verdict: models.ReviewVerdictApproved, previous: []models.ReviewFinding{open}, current: []models.ReviewFinding{resolved}},
		{name: "drop blocker", verdict: models.ReviewVerdictApproved, previous: []models.ReviewFinding{open}, wantError: true},
		{name: "downgrade blocker", verdict: models.ReviewVerdictApproved, previous: []models.ReviewFinding{open}, current: []models.ReviewFinding{downgraded}, wantError: true},
		{name: "missing evidence", verdict: models.ReviewVerdictChangesRequested, current: []models.ReviewFinding{invalid}, wantError: true},
		{name: "duplicate id", verdict: models.ReviewVerdictChangesRequested, current: []models.ReviewFinding{open, open}, wantError: true},
		{name: "no blocking finding", verdict: models.ReviewVerdictChangesRequested, current: []models.ReviewFinding{resolved}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateFindings(tc.verdict, tc.previous, tc.current); (err != nil) != tc.wantError {
				t.Fatalf("validateFindings error = %v, want error %t", err, tc.wantError)
			}
		})
	}
}
