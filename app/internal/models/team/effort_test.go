package team

import "testing"

func TestValidateEffortFollowsInstalledHarnessContracts(t *testing.T) {
	cases := []struct {
		harness, effort string
		ok              bool
	}{
		{HarnessClaude, "", true}, // native default
		{HarnessClaude, "low", true},
		{HarnessClaude, "medium", true},
		{HarnessClaude, "high", true},
		{HarnessClaude, "xhigh", false}, // not documented by Claude Code 2.1.59
		{HarnessClaude, "HIGH", false},
		{HarnessCodex, "", true},
		{HarnessCodex, "minimal", true},
		{HarnessCodex, "xhigh", true}, // Codex efforts are advertised per model
		{HarnessCodex, "high;rm", false},
		{HarnessCodex, `high" -c x="y`, false},
		{HarnessCodex, "1high", false},
		{HarnessCodex, "a234567890123456789012345678901234", false},
		{"Other", "high", false},
		{"Other", "", true},
	}
	for _, c := range cases {
		if err := ValidateEffort(c.harness, c.effort); (err == nil) != c.ok {
			t.Errorf("ValidateEffort(%q, %q) = %v, want ok=%v", c.harness, c.effort, err, c.ok)
		}
	}
}
