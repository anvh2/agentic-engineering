package workflow

import (
	"context"
	"fmt"
	"strings"

	observability "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/budget"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
)

func (s *service) issueSpend(ctx context.Context, e *execution) (budget.Spend, error) {
	logger := s.log.WithName("Workflow.issueSpend")
	rows, err := s.store.IssueExecutions(ctx, e.row.IssueID)
	if err != nil {
		logger.Error(err, "Store.IssueExecutions", "issue_id", e.row.IssueID)
		return budget.Spend{}, err
	}
	var spend budget.Spend
	for _, row := range rows {
		totals, err := s.store.ExecutionSpend(ctx, row.ID)
		if err != nil {
			logger.Error(err, "Store.ExecutionSpend", "execution_id", row.ID)
			return budget.Spend{}, err
		}
		spend.Add(totals)
	}
	return spend, nil
}

func (s *service) desktopSettings(ctx context.Context) (models.DesktopSettings, error) {
	settings, err := s.store.Settings(ctx)
	if err != nil {
		s.log.WithName("Workflow.desktopSettings").Error(err, "Store.Settings")
		return models.DesktopSettings{}, err
	}
	return settings.Metadata.Desktop, nil
}

func (s *service) gateUnreadableSettings(ctx context.Context, e *execution, trace *tracing.Attempt, span *tracing.Span) error {
	s.mu.Lock()
	last := e.lastBudget
	s.mu.Unlock()
	if last != nil && last.BudgetEnforcement != models.BudgetEnforcementHard {
		s.recordBudgetDecision(ctx, e, trace, span, *last, budget.Spend{}, budget.Limit(*last), budget.Verdict{Decision: budget.DecisionSettingsUnreadable}, observability.CoverageStatusUnavailable)
		return nil
	}
	verdict := budget.Verdict{Decision: budget.DecisionSettingsUnreadable, Stop: true}
	s.recordBudgetDecision(ctx, e, trace, span, models.DesktopSettings{}, budget.Spend{}, 0, verdict, observability.CoverageStatusUnavailable)
	return fmt.Errorf("%w: the budget settings could not be read", erp.IssueBudgetUnverifiable)
}

func (s *service) budgetGate(ctx context.Context, e *execution, trace *tracing.Attempt, span *tracing.Span, harness models.Harness) (float64, error) {
	settings, err := s.desktopSettings(ctx)
	if err != nil {
		return 0, s.gateUnreadableSettings(ctx, e, trace, span)
	}
	s.mu.Lock()
	e.lastBudget = &settings
	s.mu.Unlock()
	limit := budget.Limit(settings)
	if limit == 0 {
		return 0, nil
	}
	hard := settings.BudgetEnforcement == models.BudgetEnforcementHard
	spend, err := s.issueSpend(ctx, e)
	if err != nil {
		verdict := budget.Verdict{Decision: budget.DecisionSpendUnreadable, Stop: hard}
		s.recordBudgetDecision(ctx, e, trace, span, settings, budget.Spend{}, limit, verdict, observability.CoverageStatusUnavailable)
		if hard {
			return 0, fmt.Errorf("%w: the recorded spend could not be read", erp.IssueBudgetUnverifiable)
		}
		return 0, nil
	}
	verdict := budget.Decide(settings, spend)
	if hard && harness == models.HarnessCodex && !verdict.Stop {
		verdict = budget.Verdict{Decision: budget.DecisionHarnessUnmeasurable, Stop: true}
		s.recordBudgetDecision(ctx, e, trace, span, settings, spend, limit, verdict, observability.CoverageStatusUnavailable)
		return 0, fmt.Errorf("%w: Codex does not report cost or enforce a native dollar cap", erp.IssueBudgetUnverifiable)
	}
	if verdict.Decision != "" {
		s.recordBudgetDecision(ctx, e, trace, span, settings, spend, limit, verdict, spend.Coverage())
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

func (s *service) recordBudgetDecision(ctx context.Context, e *execution, trace *tracing.Attempt, span *tracing.Span, settings models.DesktopSettings, spend budget.Spend, limit int64, v budget.Verdict, coverage observability.CoverageStatus) {
	key := fmt.Sprintf("%d/%s", e.attempt.Number, v.Decision)
	s.mu.Lock()
	if e.budgetDecisions == nil {
		e.budgetDecisions = map[string]bool{}
	}
	first := !e.budgetDecisions[key]
	e.budgetDecisions[key] = true
	s.mu.Unlock()
	if !first {
		trace.RetryBudget(key)
		return
	}
	s.notice(ctx, e, "budget-"+key, budget.Describe(v.Decision, settings, spend, limit))
	attributes := map[string]string{
		"decision": v.Decision, "enforcement": identifierOr(strings.ToUpper(string(settings.BudgetEnforcement)), "UNKNOWN"), "coverage": string(coverage),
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
