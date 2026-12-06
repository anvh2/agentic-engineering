package core

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
	"github.com/anvh2/agentic-engineering/app/internal/store"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// usageCounters are one provider report's numbers. Nil means not reported.
type usageCounters struct {
	UncachedInput *int64   `json:"uncached_input"`
	CacheRead     *int64   `json:"cache_read"`
	CacheWrite    *int64   `json:"cache_write"`
	Output        *int64   `json:"output"`
	Reasoning     *int64   `json:"reasoning"`
	Cost          *float64 `json:"cost_usd"`
}

func countersOf(u agent.Usage) usageCounters {
	return usageCounters{
		UncachedInput: u.UncachedInput,
		CacheRead:     u.CacheRead,
		CacheWrite:    u.CacheWrite,
		Output:        u.Output,
		Reasoning:     u.Reasoning,
		Cost:          u.CostUSDEstimate,
	}
}

// since subtracts an explicitly cumulative provider report. A regression is
// unknown, never guessed to be an invocation counter reset.
func (c usageCounters) since(previous usageCounters) usageCounters {
	sub := func(now, then *int64) *int64 {
		if now == nil || then == nil || *now < *then {
			return nil
		}
		n := *now - *then
		return &n
	}
	out := usageCounters{
		UncachedInput: sub(c.UncachedInput, previous.UncachedInput),
		CacheRead:     sub(c.CacheRead, previous.CacheRead),
		CacheWrite:    sub(c.CacheWrite, previous.CacheWrite),
		Output:        sub(c.Output, previous.Output),
		Reasoning:     sub(c.Reasoning, previous.Reasoning),
	}
	if c.Cost != nil && previous.Cost != nil && *c.Cost >= *previous.Cost {
		cost := max(*c.Cost-*previous.Cost, 0)
		out.Cost = &cost
	}
	return out
}

// recordUsage stores one turn's usage. Session totals are converted to the
// turn's share against the session's previous report for the same model. Work
// of an earlier turn that ended without a report is therefore counted in the
// next report.
func (s *Service) recordUsage(ctx context.Context, tx store.Coordination, turnID string, u agent.Usage) error {
	share := countersOf(u)
	cumulative := ""
	if u.SessionCumulative {
		encoded, err := json.Marshal(share)
		if err != nil {
			return err
		}
		cumulative = string(encoded)
		previous, err := tx.FindPreviousUsage(ctx, turnID, string(u.Provider), u.Model)
		if err != nil && !errors.Is(err, store.ErrMissing) {
			return err
		}
		if err == nil {
			var before usageCounters
			if err := json.Unmarshal([]byte(previous), &before); err != nil {
				return err
			}
			share = share.since(before)
		} else if u.Provider == agent.Claude && u.Turn != nil {
			// The stream proved a resumed Claude session total, but there is no
			// earlier total to subtract (the session's earlier turns predate
			// D-18 or ran in a persistent process). Those turns are already
			// recorded, so the total is not this turn's share: tokens come only
			// from the verified per-turn counters below, and the cost is
			// unknown rather than counted twice.
			share = usageCounters{}
		}
		if t := u.Turn; t != nil {
			// The stream proved this turn's own tokens; they win over a
			// difference of totals.
			share.UncachedInput, share.CacheRead, share.CacheWrite, share.Output = &t.UncachedInput, &t.CacheRead, &t.CacheWrite, &t.Output
		}
	}
	kind := "UNKNOWN"
	if share.Cost != nil {
		kind = "PROVIDER_API_EQUIVALENT_ESTIMATE"
	}
	raw := string(u.Raw)
	if raw == "" {
		raw = "null"
	}
	// An unused model keeps its row so the next report still has a baseline.
	usage := coordination.UsageRecord{
		TurnID: turnID,
		TurnUsageSummary: TurnUsageSummary{
			Provider:      string(u.Provider),
			Model:         u.Model,
			UncachedInput: share.UncachedInput,
			CacheRead:     share.CacheRead,
			CacheWrite:    share.CacheWrite,
			Output:        share.Output,
			Reasoning:     share.Reasoning,
			CostUSD:       share.Cost,
			CostKind:      kind,
			PeakContext:   u.PeakContext,
		},
		NormalizationVersion: u.NormalizationVersion,
		Raw:                  raw,
		Cumulative:           cumulative,
		CreatedAt:            s.now(),
	}
	return tx.InsertUsage(ctx, usage)
}
