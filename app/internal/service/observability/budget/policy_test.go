package budget

import (
	"testing"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

func TestDecideBudgetPolicy(t *testing.T) {
	const cent = MicroUSDPerCent
	warn := configuration.DesktopSettings{
		BudgetCents:       100,
		BudgetEnforcement: configuration.BudgetEnforcementWarn,
	} // $1.00
	hard := configuration.DesktopSettings{
		BudgetCents:       100,
		BudgetEnforcement: configuration.BudgetEnforcementHard,
	}
	none := configuration.DesktopSettings{BudgetEnforcement: configuration.BudgetEnforcementHard}
	complete := func(micro int64) Spend { return Spend{MicroUSD: micro, Reported: 2} }
	cases := []struct {
		name     string
		settings configuration.DesktopSettings
		spend    Spend
		decision string
		stop     bool
	}{
		{"no budget never decides", none, complete(900 * cent), "", false},
		{"below the soft line is silent", hard, complete(79 * cent), "", false},
		{"soft line warns in warn mode", warn, complete(80 * cent), DecisionSoft, false},
		{"soft line warns in hard mode", hard, complete(80 * cent), DecisionSoft, false},
		{"warn mode never stops", warn, complete(100 * cent), DecisionExceeded, false},
		{"hard mode stops exactly at the limit", hard, complete(100 * cent), DecisionHardStop, true},
		{"hard mode stops past the limit", hard, complete(250 * cent), DecisionHardStop, true},
		{"unset enforcement is warn", configuration.DesktopSettings{BudgetCents: 100}, complete(150 * cent), DecisionExceeded, false},
		{"hard mode with no reported cost cannot promise a limit", hard, Spend{Unreported: 2}, DecisionUnmeasurable, true},
		{"hard mode with only unmeasured turns cannot promise a limit", hard, Spend{Unmeasured: 1}, DecisionUnmeasurable, true},
		{"warn mode with no reported cost is silent", warn, Spend{Unreported: 2}, "", false},
		{"hard mode with partial cost stops", hard, Spend{MicroUSD: 10 * cent, Reported: 1, Unreported: 1}, DecisionPartialSpend, true},
		{"partial cost takes precedence over soft warning", hard, Spend{MicroUSD: 90 * cent, Reported: 1, Unreported: 1}, DecisionPartialSpend, true},
		{"partial cost still stops once the reported part reaches the limit", hard, Spend{MicroUSD: 100 * cent, Reported: 1, Unreported: 3}, DecisionHardStop, true},
		{"a fresh issue under hard mode is silent", hard, Spend{}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Decide(tc.settings, tc.spend)
			if got.Decision != tc.decision || got.Stop != tc.stop {
				t.Fatalf("Decide = %+v, want decision %q stop %v", got, tc.decision, tc.stop)
			}
		})
	}
}

func TestSpendCoverage(t *testing.T) {
	cases := map[string]struct {
		spend Spend
		want  observability.CoverageStatus
	}{
		"nothing ran":                       {Spend{}, observability.CoverageStatusComplete},
		"all reported":                      {Spend{Reported: 3}, observability.CoverageStatusComplete},
		"none reported":                     {Spend{Unreported: 3}, observability.CoverageStatusUnavailable},
		"some reported":                     {Spend{Reported: 1, Unreported: 2}, observability.CoverageStatusPartial},
		"a finished turn recorded no usage": {Spend{Reported: 1, Unmeasured: 1}, observability.CoverageStatusPartial},
		"only unmeasured turns":             {Spend{Unmeasured: 1}, observability.CoverageStatusUnavailable},
	}
	for name, tc := range cases {
		if got := tc.spend.Coverage(); got != tc.want {
			t.Errorf("%s: coverage = %s, want %s", name, got, tc.want)
		}
	}
}

func TestGuarantee(t *testing.T) {
	hard := configuration.DesktopSettings{
		BudgetCents:       100,
		BudgetEnforcement: configuration.BudgetEnforcementHard,
	}
	warn := configuration.DesktopSettings{
		BudgetCents:       100,
		BudgetEnforcement: configuration.BudgetEnforcementWarn,
	}
	cases := map[string]struct {
		settings configuration.DesktopSettings
		spend    Spend
		want     string
	}{
		"all reported":  {hard, Spend{Reported: 3}, GuaranteeReportedOnly},
		"some reported": {hard, Spend{Reported: 1, Unreported: 1}, GuaranteeReportedOnly},
		"none reported": {hard, Spend{Unreported: 1}, GuaranteeNone},
		"warn only":     {warn, Spend{Reported: 3}, GuaranteeNotApplicable},
		"no budget":     {configuration.DesktopSettings{}, Spend{Reported: 3}, GuaranteeNotApplicable},
	}
	for name, tc := range cases {
		if got := Guarantee(tc.settings, tc.spend.Coverage()); got != tc.want {
			t.Errorf("%s: guarantee = %s, want %s", name, got, tc.want)
		}
	}
}
