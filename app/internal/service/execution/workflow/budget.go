package workflow

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/budget"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
)

// issueSpend sums the recorded spend of every objective of the issue, including
// objectives abandoned by fresh starts, since the budget is per issue. The store
// aggregates; no page of turns is ever read, so nothing is truncated.
func (s *Service) issueSpend(ctx context.Context, e *execution) (budget.Spend, error) {
	s.mu.Lock()
	objectives := slices.Clone(e.history)
	if e.view.ObjectiveID != "" {
		objectives = append(objectives, e.view.ObjectiveID)
	}
	s.mu.Unlock()
	var spend budget.Spend
	for _, objective := range objectives {
		totals, err := s.runtime.ObjectiveSpend(ctx, objective)
		if err != nil {
			return budget.Spend{}, err
		}
		spend.Add(totals)
	}
	return spend, nil
}

// gateUnreadableSettings decides a turn whose budget settings could not be
// read. The mode in force is unknown: only a previously read, non-HARD budget
// lets the turn proceed; anything else could be a hard budget, so it stops.
func (s *Service) gateUnreadableSettings(e *execution, trace *tracing.Attempt, span *tracing.Span) error {
	s.mu.Lock()
	last := e.lastBudget
	s.mu.Unlock()
	if last != nil && last.Enforcement() != configuration.BudgetEnforcementHard {
		s.recordBudgetDecision(e, trace, span, *last, budget.Spend{}, budget.Limit(*last), budget.Verdict{Decision: budget.DecisionSettingsUnreadable}, observability.CoverageStatusUnavailable)
		return nil
	}
	verdict := budget.Verdict{Decision: budget.DecisionSettingsUnreadable, Stop: true}
	unknown := configuration.DesktopSettings{}
	s.recordBudgetDecision(e, trace, span, unknown, budget.Spend{}, 0, verdict, observability.CoverageStatusUnavailable)
	return fmt.Errorf("%w: the budget settings could not be read", erp.IssueBudgetUnverifiable)
}

// unreadableSpend stops a turn under a hard budget whose spend is unknown.
func unreadableSpend(hard bool) error {
	if !hard {
		return nil
	}
	return fmt.Errorf("%w: the recorded spend could not be read", erp.IssueBudgetUnverifiable)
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
		return 0, s.gateUnreadableSettings(e, trace, span)
	}
	s.mu.Lock()
	e.lastBudget = &settings
	s.mu.Unlock()
	limit := budget.Limit(settings)
	if limit == 0 {
		return 0, nil
	}
	hard := settings.Enforcement() == configuration.BudgetEnforcementHard
	spend, err := s.issueSpend(ctx, e)
	if err != nil {
		verdict := budget.Verdict{Decision: budget.DecisionSpendUnreadable, Stop: hard}
		s.recordBudgetDecision(e, trace, span, settings, budget.Spend{}, limit, verdict, observability.CoverageStatusUnavailable)
		return 0, unreadableSpend(hard)
	}
	verdict := budget.Decide(settings, spend)
	if hard && strings.EqualFold(harness, "codex") && !verdict.Stop {
		verdict = budget.Verdict{Decision: budget.DecisionHarnessUnmeasurable, Stop: true}
		s.recordBudgetDecision(e, trace, span, settings, spend, limit, verdict, observability.CoverageStatusUnavailable)
		return 0, fmt.Errorf("%w: Codex does not report cost or enforce a native dollar cap", erp.IssueBudgetUnverifiable)
	}
	if verdict.Decision != "" {
		s.recordBudgetDecision(e, trace, span, settings, spend, limit, verdict, spend.Coverage())
	}
	switch {
	case verdict.Decision == budget.DecisionHardStop:
		return 0, fmt.Errorf("%w: reported estimate $%.2f of $%.2f", erp.IssueBudgetReached,
			float64(spend.MicroUSD)/1e6, float64(limit)/1e6)
	case verdict.Stop:
		return 0, fmt.Errorf("%w: recorded cost coverage is %s", erp.IssueBudgetUnverifiable, spend.Coverage())
	case hard:
		return float64(limit-spend.MicroUSD) / 1e6, nil
	}
	return 0, nil
}

// recordBudgetDecision persists a decision once per attempt and decision kind:
// an activity entry, a budget snapshot and a trace event.
func (s *Service) recordBudgetDecision(e *execution, trace *tracing.Attempt, span *tracing.Span, settings configuration.DesktopSettings, spend budget.Spend, limit int64, v budget.Verdict, coverage observability.CoverageStatus) {
	key := fmt.Sprintf("%d/%s", e.view.Attempt, v.Decision)
	s.mu.Lock()
	if e.budgetDecisions == nil {
		e.budgetDecisions = map[string]bool{}
	}
	first := !e.budgetDecisions[key]
	e.budgetDecisions[key] = true
	if first {
		s.recordLocked(e, "budget", "Runtime", budget.Describe(v.Decision, settings, spend, limit))
	}
	s.mu.Unlock()
	if !first {
		trace.RetryBudget(key) // only if the recorder refused the first snapshot
		return
	}
	attributes := map[string]string{
		"decision": v.Decision, "enforcement": identifierOr(string(settings.Enforcement()), "UNKNOWN"), "coverage": string(coverage),
		"enforcement_guarantee": budget.Guarantee(settings, coverage), "limit_micro_usd": fmt.Sprint(limit), "spend_micro_usd": fmt.Sprint(spend.MicroUSD),
		"reported_records": fmt.Sprint(spend.Reported), "unreported_records": fmt.Sprint(spend.Unreported),
		"turns_without_usage": fmt.Sprint(spend.Unmeasured),
	}
	span.Event(budget.EventDecision, attributes)
	known := spend.MicroUSD
	var limitPtr *int64
	if limit > 0 {
		limitPtr = &limit
	}
	trace.Budget(key, limitPtr, &known, coverage)
}
