package issues

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/anvh2/agentic-engineering/app/internal/models/observability"
	"github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/tracing"
)

// softBudgetPercent is the share of the budget at which the Director is told
// the issue is close. It is a warning in every mode.
const softBudgetPercent = 80

// Budget decisions. Each one is recorded once per attempt as a trace event and
// an activity entry, so the reason a turn did not start is never only a log line.
const (
	budgetDecisionSoft               = "SOFT_LIMIT"
	budgetDecisionExceeded           = "LIMIT_PASSED_WARN_ONLY"
	budgetDecisionHardStop           = "HARD_STOP"
	budgetDecisionPartialSpend       = "PARTIAL_SPEND"
	budgetDecisionUnmeasurable       = "UNMEASURABLE"
	budgetEventName                  = "budget.decision"
	budgetPolicyEvent                = "budget.policy"
	budgetCoverageComplete           = "COMPLETE"
	budgetCoveragePartial            = "PARTIAL"
	budgetCoverageUnavailable        = "UNAVAILABLE"
	microUSDPerCent            int64 = 10_000
)

// budgetSpend is what the harnesses reported for one issue so far. Costs are
// provider-reported API-equivalent estimates, never a bill, and a turn whose
// harness reports no cost (Codex) is counted as unreported rather than as zero.
type budgetSpend struct {
	micro      int64
	reported   int
	unreported int
}

func (b budgetSpend) coverage() string {
	switch {
	case b.reported == 0 && b.unreported == 0:
		return budgetCoverageComplete // nothing ran yet: nothing is missing
	case b.reported == 0:
		return budgetCoverageUnavailable
	case b.unreported > 0:
		return budgetCoveragePartial
	default:
		return budgetCoverageComplete
	}
}

// budgetVerdict is the pure decision for one spend against one budget. Keeping
// it free of I/O is what makes the policy testable without a harness.
type budgetVerdict struct {
	decision string // empty when nothing needs recording
	stop     bool
}

func decideBudget(settings team.DesktopSettings, spend budgetSpend) budgetVerdict {
	if settings.BudgetCents <= 0 {
		return budgetVerdict{}
	}
	limit := settings.BudgetCents * microUSDPerCent
	hard := settings.Enforcement() == team.BudgetEnforcementHard
	switch {
	case spend.micro >= limit && hard:
		return budgetVerdict{decision: budgetDecisionHardStop, stop: true}
	case spend.micro >= limit:
		return budgetVerdict{decision: budgetDecisionExceeded}
	case spend.micro*100 >= limit*softBudgetPercent:
		return budgetVerdict{decision: budgetDecisionSoft}
	case hard && spend.coverage() == budgetCoverageUnavailable:
		return budgetVerdict{decision: budgetDecisionUnmeasurable}
	case hard && spend.coverage() == budgetCoveragePartial:
		return budgetVerdict{decision: budgetDecisionPartialSpend}
	}
	return budgetVerdict{}
}

// issueSpend sums the reported cost of every turn of the issue, including
// objectives abandoned by fresh starts, since the budget is per issue.
func (s *Service) issueSpend(ctx context.Context, e *execution) (budgetSpend, error) {
	s.mu.Lock()
	objectives := slices.Clone(e.history)
	if e.view.ObjectiveID != "" {
		objectives = append(objectives, e.view.ObjectiveID)
	}
	s.mu.Unlock()
	var spend budgetSpend
	for _, objective := range objectives {
		turns, err := s.store.ListTurns(ctx, objective, maxTurnsForSpend)
		if err != nil {
			return spend, err
		}
		for _, turn := range turns {
			for _, usage := range turn.Usage {
				if usage.CostUSD == nil {
					spend.unreported++
					continue
				}
				spend.reported++
				spend.micro += int64(math.Round(*usage.CostUSD * 1e6))
			}
		}
	}
	return spend, nil
}

// maxTurnsForSpend bounds the history read for one objective. It matches the
// limit the execution view itself uses.
const maxTurnsForSpend = 500

// budgetGate runs before every native turn. Under HARD enforcement it refuses
// to start a turn once the reported estimate has reached the budget; in every
// mode it records each distinct decision once per attempt. It returns the
// remaining dollars a native harness may be capped to, or zero for no cap.
func (s *Service) budgetGate(ctx context.Context, e *execution, trace *tracing.Attempt, span *tracing.Span) (float64, error) {
	if s.settings == nil {
		return 0, nil
	}
	settings, err := s.settings(ctx)
	if err != nil {
		// An unreadable budget must not silently become "no budget" under HARD,
		// but it also cannot be evaluated: say so and continue.
		s.mu.Lock()
		s.recordLocked(e, "budget", "Runtime", "Budget could not be read; this turn is not budget-checked")
		s.mu.Unlock()
		return 0, nil
	}
	if settings.BudgetCents <= 0 {
		return 0, nil
	}
	spend, err := s.issueSpend(ctx, e)
	if err != nil {
		s.mu.Lock()
		s.recordLocked(e, "budget", "Runtime", "Spend could not be read; this turn is not budget-checked")
		s.mu.Unlock()
		return 0, nil
	}
	verdict := decideBudget(settings, spend)
	limit := settings.BudgetCents * microUSDPerCent
	if verdict.decision != "" {
		s.recordBudgetDecision(e, trace, span, settings, spend, limit, verdict)
	}
	if verdict.stop {
		return 0, fmt.Errorf("%w: reported estimate $%.2f of $%.2f", erp.IssueBudgetReached,
			float64(spend.micro)/1e6, float64(limit)/1e6)
	}
	if settings.Enforcement() == team.BudgetEnforcementHard {
		return float64(limit-spend.micro) / 1e6, nil
	}
	return 0, nil
}

// recordBudgetDecision persists a decision once per attempt and decision kind.
func (s *Service) recordBudgetDecision(e *execution, trace *tracing.Attempt, span *tracing.Span, settings team.DesktopSettings, spend budgetSpend, limit int64, v budgetVerdict) {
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
		return
	}
	known := spend.micro
	coverage := observability.CoverageStatus(spend.coverage())
	trace.Budget(key, &limit, &known, coverage)
	span.Event(budgetEventName, map[string]string{
		"decision": v.decision, "enforcement": settings.Enforcement(), "coverage": spend.coverage(),
		"limit_micro_usd": fmt.Sprint(limit), "spend_micro_usd": fmt.Sprint(spend.micro),
		"reported_turns": fmt.Sprint(spend.reported), "unreported_turns": fmt.Sprint(spend.unreported),
	})
}

func budgetText(decision string, settings team.DesktopSettings, spend budgetSpend, limit int64) string {
	figures := fmt.Sprintf("reported estimate $%.2f of $%.2f", float64(spend.micro)/1e6, float64(limit)/1e6)
	switch decision {
	case budgetDecisionHardStop:
		return "Budget reached, execution stopped before the next turn: " + figures + ". Raise the budget or switch to warn only, then retry."
	case budgetDecisionExceeded:
		return "Budget passed (warn only, execution continues): " + figures
	case budgetDecisionSoft:
		return fmt.Sprintf("Budget %d%% used: %s", softBudgetPercent, figures)
	case budgetDecisionPartialSpend:
		return fmt.Sprintf("Hard budget enforces the reported estimate only: %d turn(s) reported no cost (%s)", spend.unreported, figures)
	default:
		return "Hard budget cannot be measured: no turn of this issue reported a cost, so nothing is enforced yet"
	}
}
