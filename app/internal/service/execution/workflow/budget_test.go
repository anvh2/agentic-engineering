package issues

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

type unavailableSpendStore struct{ Store }

func (unavailableSpendStore) ObjectiveSpend(context.Context, string) (observability.SpendTotals, error) {
	return observability.SpendTotals{}, errors.New("sqlite unavailable")
}

func TestHardBudgetStopsWhenSpendPersistenceCannotBeRead(t *testing.T) {
	s := &Service{store: unavailableSpendStore{}, settings: func(context.Context) (configuration.DesktopSettings, error) {
		return configuration.DesktopSettings{BudgetCents: 100, BudgetEnforcement: configuration.BudgetEnforcementHard}, nil
	}}
	e := &execution{}
	e.view.ObjectiveID = "objective"
	if _, err := s.budgetGate(t.Context(), e, nil, nil, "claude"); !errors.Is(err, erp.IssueBudgetUnverifiable) {
		t.Fatalf("unreadable persisted spend must stop HARD before a turn: %v", err)
	}
	if len(e.view.Activity) != 1 || e.view.Activity[0].Kind != "budget" {
		t.Fatalf("the failure decision must remain visible: %+v", e.view.Activity)
	}
}

func TestDecideBudgetPolicy(t *testing.T) {
	const cent = microUSDPerCent
	warn := configuration.DesktopSettings{BudgetCents: 100, BudgetEnforcement: configuration.BudgetEnforcementWarn} // $1.00
	hard := configuration.DesktopSettings{BudgetCents: 100, BudgetEnforcement: configuration.BudgetEnforcementHard}
	none := configuration.DesktopSettings{BudgetEnforcement: configuration.BudgetEnforcementHard}
	complete := func(micro int64) budgetSpend { return budgetSpend{micro: micro, reported: 2} }
	cases := []struct {
		name     string
		settings configuration.DesktopSettings
		spend    budgetSpend
		decision string
		stop     bool
	}{
		{"no budget never decides", none, complete(900 * cent), "", false},
		{"below the soft line is silent", hard, complete(79 * cent), "", false},
		{"soft line warns in warn mode", warn, complete(80 * cent), budgetDecisionSoft, false},
		{"soft line warns in hard mode", hard, complete(80 * cent), budgetDecisionSoft, false},
		{"warn mode never stops", warn, complete(100 * cent), budgetDecisionExceeded, false},
		{"hard mode stops exactly at the limit", hard, complete(100 * cent), budgetDecisionHardStop, true},
		{"hard mode stops past the limit", hard, complete(250 * cent), budgetDecisionHardStop, true},
		{"unset enforcement is warn", configuration.DesktopSettings{BudgetCents: 100}, complete(150 * cent), budgetDecisionExceeded, false},
		{"hard mode with no reported cost cannot promise a limit", hard, budgetSpend{unreported: 2}, budgetDecisionUnmeasurable, true},
		{"hard mode with only unmeasured turns cannot promise a limit", hard, budgetSpend{unmeasured: 1}, budgetDecisionUnmeasurable, true},
		{"warn mode with no reported cost is silent", warn, budgetSpend{unreported: 2}, "", false},
		{"hard mode with partial cost stops", hard, budgetSpend{micro: 10 * cent, reported: 1, unreported: 1}, budgetDecisionPartialSpend, true},
		{"partial cost takes precedence over soft warning", hard, budgetSpend{micro: 90 * cent, reported: 1, unreported: 1}, budgetDecisionPartialSpend, true},
		{"partial cost still stops once the reported part reaches the limit", hard, budgetSpend{micro: 100 * cent, reported: 1, unreported: 3}, budgetDecisionHardStop, true},
		{"a fresh issue under hard mode is silent", hard, budgetSpend{}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := decideBudget(tc.settings, tc.spend)
			if got.decision != tc.decision || got.stop != tc.stop {
				t.Fatalf("decideBudget = %+v, want decision %q stop %v", got, tc.decision, tc.stop)
			}
		})
	}
}

func TestBudgetSpendCoverage(t *testing.T) {
	cases := map[string]struct {
		spend budgetSpend
		want  string
	}{
		"nothing ran":                       {budgetSpend{}, budgetCoverageComplete},
		"all reported":                      {budgetSpend{reported: 3}, budgetCoverageComplete},
		"none reported":                     {budgetSpend{unreported: 3}, budgetCoverageUnavailable},
		"some reported":                     {budgetSpend{reported: 1, unreported: 2}, budgetCoveragePartial},
		"a finished turn recorded no usage": {budgetSpend{reported: 1, unmeasured: 1}, budgetCoveragePartial},
		"only unmeasured turns":             {budgetSpend{unmeasured: 1}, budgetCoverageUnavailable},
	}
	for name, tc := range cases {
		if got := tc.spend.coverage(); got != tc.want {
			t.Errorf("%s: coverage = %s, want %s", name, got, tc.want)
		}
	}
}

func TestBudgetSpendGuarantee(t *testing.T) {
	cases := map[string]struct {
		spend budgetSpend
		want  string
	}{
		"all reported":  {budgetSpend{reported: 3}, guaranteeReportedOnly},
		"some reported": {budgetSpend{reported: 1, unreported: 1}, guaranteeReportedOnly},
		"none reported": {budgetSpend{unreported: 1}, guaranteeNone},
	}
	for name, tc := range cases {
		if got := tc.spend.guarantee(); got != tc.want {
			t.Errorf("%s: guarantee = %s, want %s", name, got, tc.want)
		}
	}
}
