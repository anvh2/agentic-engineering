// Package budget decides what a Director's budget means for the reported cost
// of an issue. It is pure policy: reading settings and spend, stopping a turn
// and recording a decision belong to the execution that asks.
package budget

import (
	"fmt"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

// SoftPercent is the share of the budget at which the Director is told the
// issue is close. It is a warning in every mode.
const SoftPercent = 80

// MicroUSDPerCent converts a budget in cents to the unit cost is recorded in.
const MicroUSDPerCent int64 = 10_000

// Decisions. Each one is recorded once per attempt as a trace event and an
// activity entry, so the reason a turn did not start is never only a log line.
const (
	DecisionSoft                = "SOFT_LIMIT"
	DecisionExceeded            = "LIMIT_PASSED_WARN_ONLY"
	DecisionHardStop            = "HARD_STOP"
	DecisionPartialSpend        = "PARTIAL_SPEND"
	DecisionUnmeasurable        = "UNMEASURABLE"
	DecisionHarnessUnmeasurable = "HARNESS_COST_UNAVAILABLE"
	DecisionSettingsUnreadable  = "SETTINGS_UNAVAILABLE"
	DecisionSpendUnreadable     = "SPEND_UNAVAILABLE"
)

// Trace events that carry the budget in force and the decisions made under it.
const (
	EventPolicy   = "budget.policy"
	EventDecision = "budget.decision"
)

// Enforcement coverage says what a HARD budget can check from recorded cost
// estimates. No value promises the provider's total bill.
const (
	GuaranteeReportedOnly  = "REPORTED_ONLY"  // recorded estimates cannot guarantee total provider spend
	GuaranteeNone          = "NONE"           // nothing could be measured: no enforcement is possible
	GuaranteeNotApplicable = "NOT_APPLICABLE" // no budget, or warn only
)

// Spend is what the harnesses reported for one issue so far. Costs are
// provider-reported API-equivalent estimates, never a bill, and a turn whose
// harness reports no cost (Codex) is counted as unreported rather than as zero.
// A finished turn with no usage row, or only a PARTIAL one, is also unmeasured,
// not free.
type Spend struct {
	MicroUSD   int64
	Reported   int
	Unreported int
	Unmeasured int
}

// Add includes the recorded totals of one objective of the issue.
func (s *Spend) Add(totals observabilityapi.SpendTotals) {
	s.MicroUSD += totals.CostMicroUSD
	s.Reported += totals.ReportedRecords
	s.Unreported += totals.UnreportedRecords
	s.Unmeasured += totals.TurnsWithoutUsage
}

// Coverage says how much of the spend is known.
func (s Spend) Coverage() observability.CoverageStatus {
	missing := s.Unreported + s.Unmeasured
	switch {
	case s.Reported == 0 && missing == 0:
		return observability.CoverageStatusComplete // nothing ran yet: nothing is missing
	case s.Reported == 0:
		return observability.CoverageStatusUnavailable
	case missing > 0:
		return observability.CoverageStatusPartial
	default:
		return observability.CoverageStatusComplete
	}
}

// Verdict is the decision for one spend against one budget.
type Verdict struct {
	Decision string // empty when nothing needs recording
	Stop     bool
}

// Limit is the budget in micro dollars; zero means no budget.
func Limit(settings configuration.DesktopSettings) int64 {
	return max(settings.BudgetCents, 0) * MicroUSDPerCent
}

// Decide applies the budget to the reported spend.
func Decide(settings configuration.DesktopSettings, spend Spend) Verdict {
	limit := Limit(settings)
	if limit == 0 {
		return Verdict{}
	}
	hard := settings.Enforcement() == configuration.BudgetEnforcementHard
	switch {
	case spend.MicroUSD >= limit && hard:
		return Verdict{Decision: DecisionHardStop, Stop: true}
	case spend.MicroUSD >= limit:
		return Verdict{Decision: DecisionExceeded}
	case hard && spend.Coverage() == observability.CoverageStatusUnavailable:
		// Something already ran and no part of it was measurable: a hard budget
		// cannot be promised for the next turn, so it is not started.
		return Verdict{Decision: DecisionUnmeasurable, Stop: true}
	case hard && spend.Coverage() == observability.CoverageStatusPartial:
		return Verdict{Decision: DecisionPartialSpend, Stop: true}
	case spend.MicroUSD*100 >= limit*SoftPercent:
		return Verdict{Decision: DecisionSoft}
	}
	return Verdict{}
}

// Guarantee says what enforcement the budget can offer for spend with the
// given coverage. It describes the source of cost evidence, not total spend.
func Guarantee(settings configuration.DesktopSettings, coverage observability.CoverageStatus) string {
	if Limit(settings) == 0 || settings.Enforcement() != configuration.BudgetEnforcementHard {
		return GuaranteeNotApplicable
	}
	if coverage == observability.CoverageStatusUnavailable {
		return GuaranteeNone
	}
	return GuaranteeReportedOnly
}

// Describe is the Director-facing sentence for a decision.
func Describe(decision string, settings configuration.DesktopSettings, spend Spend, limit int64) string {
	figures := fmt.Sprintf("reported estimate $%.2f of $%.2f", float64(spend.MicroUSD)/1e6, float64(limit)/1e6)
	switch decision {
	case DecisionHardStop:
		return "Budget reached, execution stopped before the next turn: " + figures + ". Raise the budget or switch to warn only, then retry."
	case DecisionExceeded:
		return "Budget passed (warn only, execution continues): " + figures
	case DecisionSoft:
		return fmt.Sprintf("Budget %d%% used: %s", SoftPercent, figures)
	case DecisionPartialSpend:
		return fmt.Sprintf("Hard budget stopped before the next turn: %d record(s) reported no cost and %d finished turn(s) recorded no complete usage (%s). Reported cost does not establish total spend.", spend.Unreported, spend.Unmeasured, figures)
	case DecisionHarnessUnmeasurable:
		return "Hard budget stopped before a Codex turn: this harness reports no cost and provides no native dollar cap. Use a cost-reporting harness or switch to warn only."
	case DecisionSettingsUnreadable:
		if settings.BudgetCents > 0 && settings.Enforcement() != configuration.BudgetEnforcementHard {
			return "Budget settings could not be read; continuing under the last known warn-only budget"
		}
		return "Budget settings could not be read, so a hard budget cannot be ruled out: execution stopped before the next turn. Retry once the settings can be read, or switch the budget to warn only."
	case DecisionSpendUnreadable:
		if settings.Enforcement() == configuration.BudgetEnforcementHard {
			return "Recorded spend could not be read: execution stopped before the next turn because a hard budget cannot be checked"
		}
		return "Recorded spend could not be read; the warn-only budget was not checked for this turn"
	default:
		return "Hard budget cannot be measured: no recorded turn reported a cost, so nothing can be enforced and the next turn was not started. Switch to warn only, or use a harness that reports cost."
	}
}
