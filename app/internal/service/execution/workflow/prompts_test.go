package workflow

import (
	"strings"
	"testing"
)

func TestReviewVerificationRequiresApplicableEvidence(t *testing.T) {
	for _, rule := range []string{
		"Do not automatically rerun the entire suite",
		"exact reviewed revision",
		"working directory",
		"run that check or report the blocker",
		"never waive a mandatory gate",
	} {
		if !strings.Contains(reviewVerifyStep, rule) {
			t.Errorf("review policy missing %q", rule)
		}
	}
}

func TestRevisionVerificationPreservesRequiredGates(t *testing.T) {
	for _, rule := range []string{"required by the issue", "mandatory full gates", "validity is established"} {
		if !strings.Contains(reviseVerifyStep, rule) {
			t.Errorf("revision policy missing %q", rule)
		}
	}
}
