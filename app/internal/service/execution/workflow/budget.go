package issues

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
)

// softBudgetPercent is the share of the budget at which the Director is told
// the issue is close. It is a warning in every mode.
const softBudgetPercent = 80

// Budget decisions. Each one is recorded once per attempt as a trace event and
// an activity entry, so the reason a turn did not start is never only a log line.
const (
	budgetDecisionSoft                      = "SOFT_LIMIT"
	budgetDecisionExceeded                  = "LIMIT_PASSED_WARN_ONLY"
	budgetDecisionHardStop                  = "HARD_STOP"
	budgetDecisionPartialSpend              = "PARTIAL_SPEND"
	budgetDecisionUnmeasurable              = "UNMEASURABLE"
	budgetDecisionHarnessUnmeasurable       = "HARNESS_COST_UNAVAILABLE"
	budgetDecisionSettingsUnreadable        = "SETTINGS_UNAVAILABLE"
	budgetDecisionSpendUnreadable           = "SPEND_UNAVAILABLE"
	budgetEventName                         = "budget.decision"
	budgetPolicyEvent                       = "budget.policy"
	budgetCoverageComplete                  = "COMPLETE"
	budgetCoveragePartial                   = "PARTIAL"
	budgetCoverageUnavailable               = "UNAVAILABLE"
	microUSDPerCent                   int64 = 10_000
)

// Enforcement coverage says what a HARD budget can check from recorded cost
// estimates. No value promises the provider's total bill.
const (
	guaranteeReportedOnly  = "REPORTED_ONLY"  // recorded estimates cannot guarantee total provider spend
	guaranteeNone          = "NONE"           // nothing could be measured: no enforcement is possible
	guaranteeNotApplicable = "NOT_APPLICABLE" // no budget, or warn only
)

// budgetSpend is what the harnesses reported for one issue so far. Costs are
// provider-reported API-equivalent estimates, never a bill, and a turn whose
// harness reports no cost (Codex) is counted as unreported rather than as zero.
// A finished turn with no usage row, or only a PARTIAL one, is also unmeasured, not free.
type budgetSpend struct {
	micro      int64
	reported   int
	unreported int
	unmeasured int
}

func (b budgetSpend) coverage() string {
	missing := b.unreported + b.unmeasured
	switch {
	case b.reported == 0 && missing == 0:
		return budgetCoverageComplete // nothing ran yet: nothing is missing
	case b.reported == 0:
		return budgetCoverageUnavailable
	case missing > 0:
		return budgetCoveragePartial
	default:
		return budgetCoverageComplete
	}
}

// guarantee describes the source of cost evidence, not total spend.
func (b budgetSpend) guarantee() string {
	switch b.coverage() {
	case budgetCoverageUnavailable:
		return guaranteeNone
	case budgetCoveragePartial:
		return guaranteeReportedOnly
	}
	return guaranteeReportedOnly
}

// budgetVerdict is the pure decision for one spend against one budget. Keeping
// it free of I/O is what makes the policy testable without a harness.
type budgetVerdict struct {
	decision string // empty when nothing needs recording
	stop     bool
}

func decideBudget(settings configuration.DesktopSettings, spend budgetSpend) budgetVerdict {
	if settings.BudgetCents <= 0 {
		return budgetVerdict{}
	}
	limit := settings.BudgetCents * microUSDPerCent
	hard := settings.Enforcement() == configuration.BudgetEnforcementHard
	switch {
	case spend.micro >= limit && hard:
		return budgetVerdict{decision: budgetDecisionHardStop, stop: true}
	case spend.micro >= limit:
		return budgetVerdict{decision: budgetDecisionExceeded}
	case hard && spend.coverage() == budgetCoverageUnavailable:
		// Something already ran and no part of it was measurable: a hard budget
		// cannot be promised for the next turn, so it is not started.
		return budgetVerdict{decision: budgetDecisionUnmeasurable, stop: true}
	case hard && spend.coverage() == budgetCoveragePartial:
		return budgetVerdict{decision: budgetDecisionPartialSpend, stop: true}
	case spend.micro*100 >= limit*softBudgetPercent:
		return budgetVerdict{decision: budgetDecisionSoft}
	}
	return budgetVerdict{}
}

// issueSpend sums the recorded spend of every objective of the issue, including
// objectives abandoned by fresh starts, since the budget is per issue. The store
// aggregates; no page of turns is ever read, so nothing is truncated.
func (s *Service) issueSpend(ctx context.Context, e *execution) (budgetSpend, error) {
	s.mu.Lock()
	objectives := slices.Clone(e.history)
	if e.view.ObjectiveID != "" {
		objectives = append(objectives, e.view.ObjectiveID)
	}
	s.mu.Unlock()
	var spend budgetSpend
	for _, objective := range objectives {
		totals, err := s.store.ObjectiveSpend(ctx, objective)
		if err != nil {
			return budgetSpend{}, err
		}
		spend.micro += totals.CostMicroUSD
		spend.reported += totals.ReportedRecords
		spend.unreported += totals.UnreportedRecords
		spend.unmeasured += totals.TurnsWithoutUsage
	}
	return spend, nil
}

// budgetGate runs before every native turn. Under HARD enforcement it refuses
// to start a turn once the reported estimate has reached the budget, and it
// refuses to guess: a budget or a spend that cannot be read stops the turn
// unless the last budget this execution read was demonstrably not HARD. In every
// mode each distinct decision is recorded once per attempt. It returns the
// remaining dollars a native harness may be capped to, or zero for no cap.
func (s *Service) budgetGate(ctx context.Context, e *execution, trace *tracing.Attempt, span *tracing.Span, harness string) (float64, error) {
	if s.settings == nil {
		return 0, nil // no budget source is configured at all
	}
	settings, err := s.settings(ctx)
	if err != nil {
		s.mu.Lock()
		last := e.lastBudget
		s.mu.Unlock()
		// The mode in force is unknown. Only a previously read, non-HARD budget
		// lets the turn proceed; anything else could be a hard budget, so it stops.
		if last != nil && last.Enforcement() != configuration.BudgetEnforcementHard {
			s.recordBudgetDecision(e, trace, span, *last, budgetSpend{}, last.BudgetCents*microUSDPerCent, budgetVerdict{decision: budgetDecisionSettingsUnreadable}, observability.CoverageStatusUnavailable)
			return 0, nil
		}
		verdict := budgetVerdict{decision: budgetDecisionSettingsUnreadable, stop: true}
		unknown := configuration.DesktopSettings{}
		s.recordBudgetDecision(e, trace, span, unknown, budgetSpend{}, 0, verdict, observability.CoverageStatusUnavailable)
		return 0, fmt.Errorf("%w: the budget settings could not be read", erp.IssueBudgetUnverifiable)
	}
	s.mu.Lock()
	e.lastBudget = &settings
	s.mu.Unlock()
	if settings.BudgetCents <= 0 {
		return 0, nil
	}
	limit := settings.BudgetCents * microUSDPerCent
	hard := settings.Enforcement() == configuration.BudgetEnforcementHard
	spend, err := s.issueSpend(ctx, e)
	if err != nil {
		verdict := budgetVerdict{decision: budgetDecisionSpendUnreadable, stop: hard}
		s.recordBudgetDecision(e, trace, span, settings, budgetSpend{}, limit, verdict, observability.CoverageStatusUnavailable)
		if hard {
			return 0, fmt.Errorf("%w: the recorded spend could not be read", erp.IssueBudgetUnverifiable)
		}
		return 0, nil
	}
	verdict := decideBudget(settings, spend)
	if hard && strings.EqualFold(harness, "codex") && !verdict.stop {
		verdict = budgetVerdict{decision: budgetDecisionHarnessUnmeasurable, stop: true}
		s.recordBudgetDecision(e, trace, span, settings, spend, limit, verdict, observability.CoverageStatusUnavailable)
		return 0, fmt.Errorf("%w: Codex does not report cost or enforce a native dollar cap", erp.IssueBudgetUnverifiable)
	}
	if verdict.decision != "" {
		s.recordBudgetDecision(e, trace, span, settings, spend, limit, verdict, observability.CoverageStatus(spend.coverage()))
	}
	switch {
	case verdict.decision == budgetDecisionHardStop:
		return 0, fmt.Errorf("%w: reported estimate $%.2f of $%.2f", erp.IssueBudgetReached,
			float64(spend.micro)/1e6, float64(limit)/1e6)
	case verdict.stop:
		return 0, fmt.Errorf("%w: recorded cost coverage is %s", erp.IssueBudgetUnverifiable, spend.coverage())
	case hard:
		return float64(limit-spend.micro) / 1e6, nil
	}
	return 0, nil
}

// recordBudgetDecision persists a decision once per attempt and decision kind:
// an activity entry, a budget snapshot and a trace event.
func (s *Service) recordBudgetDecision(e *execution, trace *tracing.Attempt, span *tracing.Span, settings configuration.DesktopSettings, spend budgetSpend, limit int64, v budgetVerdict, coverage observability.CoverageStatus) {
	key := fmt.Sprintf("%d/%s", e.view.Attempt, v.decision)
	s.mu.Lock()
	if e.budgetDecisions == nil {
		e.budgetDecisions = map[string]bool{}
	}
	first := !e.budgetDecisions[key]
	e.budgetDecisions[key] = true
	if first {
		s.recordLocked(e, "budget", "Runtime", budgetText(v.decision, settings, spend, limit))
	}
	s.mu.Unlock()
	if !first {
		trace.RetryBudget(key) // only if the recorder refused the first snapshot
		return
	}
	guarantee := guaranteeNotApplicable
	if settings.BudgetCents > 0 && settings.Enforcement() == configuration.BudgetEnforcementHard {
		if coverage == observability.CoverageStatusUnavailable {
			guarantee = guaranteeNone
		} else {
			guarantee = spend.guarantee()
		}
	}
	attributes := map[string]string{
		"decision": v.decision, "enforcement": identifierOr(settings.Enforcement(), "UNKNOWN"), "coverage": string(coverage),
		"enforcement_guarantee": guarantee, "limit_micro_usd": fmt.Sprint(limit), "spend_micro_usd": fmt.Sprint(spend.micro),
		"reported_records": fmt.Sprint(spend.reported), "unreported_records": fmt.Sprint(spend.unreported),
		"turns_without_usage": fmt.Sprint(spend.unmeasured),
	}
	span.Event(budgetEventName, attributes)
	known := spend.micro
	var limitPtr *int64
	if limit > 0 {
		limitPtr = &limit
	}
	trace.Budget(key, limitPtr, &known, coverage)
}

func budgetText(decision string, settings configuration.DesktopSettings, spend budgetSpend, limit int64) string {
	figures := fmt.Sprintf("reported estimate $%.2f of $%.2f", float64(spend.micro)/1e6, float64(limit)/1e6)
	switch decision {
	case budgetDecisionHardStop:
		return "Budget reached, execution stopped before the next turn: " + figures + ". Raise the budget or switch to warn only, then retry."
	case budgetDecisionExceeded:
		return "Budget passed (warn only, execution continues): " + figures
	case budgetDecisionSoft:
		return fmt.Sprintf("Budget %d%% used: %s", softBudgetPercent, figures)
	case budgetDecisionPartialSpend:
		return fmt.Sprintf("Hard budget stopped before the next turn: %d record(s) reported no cost and %d finished turn(s) recorded no complete usage (%s). Reported cost does not establish total spend.", spend.unreported, spend.unmeasured, figures)
	case budgetDecisionHarnessUnmeasurable:
		return "Hard budget stopped before a Codex turn: this harness reports no cost and provides no native dollar cap. Use a cost-reporting harness or switch to warn only."
	case budgetDecisionSettingsUnreadable:
		if settings.BudgetCents > 0 && settings.Enforcement() != configuration.BudgetEnforcementHard {
			return "Budget settings could not be read; continuing under the last known warn-only budget"
		}
		return "Budget settings could not be read, so a hard budget cannot be ruled out: execution stopped before the next turn. Retry once the settings can be read, or switch the budget to warn only."
	case budgetDecisionSpendUnreadable:
		if settings.Enforcement() == configuration.BudgetEnforcementHard {
			return "Recorded spend could not be read: execution stopped before the next turn because a hard budget cannot be checked"
		}
		return "Recorded spend could not be read; the warn-only budget was not checked for this turn"
	default:
		return "Hard budget cannot be measured: no recorded turn reported a cost, so nothing can be enforced and the next turn was not started. Switch to warn only, or use a harness that reports cost."
	}
}
