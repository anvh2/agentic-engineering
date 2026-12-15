package harness

import (
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestValidateEffortFollowsInstalledHarnessContracts(t *testing.T) {
	cases := []struct {
		harness models.Harness
		effort  string
		ok      bool
	}{
		{models.HarnessClaude, "", true},
		{models.HarnessClaude, "low", true},
		{models.HarnessClaude, "medium", true},
		{models.HarnessClaude, "high", true},
		{models.HarnessClaude, "xhigh", false},
		{models.HarnessClaude, "HIGH", false},
		{models.HarnessCodex, "", true},
		{models.HarnessCodex, "minimal", true},
		{models.HarnessCodex, "xhigh", true},
		{models.HarnessCodex, "high;rm", false},
		{models.HarnessCodex, `high" -c x="y`, false},
		{models.HarnessCodex, "1high", false},
		{models.HarnessCodex, "a234567890123456789012345678901234", false},
		{"Other", "high", false},
		{"Other", "", true},
	}
	for _, c := range cases {
		if err := ValidateEffort(c.harness, c.effort); (err == nil) != c.ok {
			t.Errorf("ValidateEffort(%q, %q) = %v, want ok=%v", c.harness, c.effort, err, c.ok)
		}
	}
}
