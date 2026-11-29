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

func (c usageCounters) counts() []*int64 {
	return []*int64{c.UncachedInput, c.CacheRead, c.CacheWrite, c.Output, c.Reasoning}
}

// since returns the share of c added after previous, both totals of one native
// session. A smaller total means the harness restarted its counters, so c
// already describes only the new work. A counter missing on either side stays
// unknown.
func (c usageCounters) since(previous usageCounters) usageCounters {
	before := previous.counts()
	for i, now := range c.counts() {
		if now != nil && before[i] != nil && *now < *before[i] {
			return c
		}
	}
	sub := func(now, then *int64) *int64 {
		if now == nil || then == nil {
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
	if c.Cost != nil && previous.Cost != nil {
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
		}
	}
	kind := "unknown"
	if share.Cost != nil {
		kind = "provider_api_equivalent_estimate"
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
		},
		NormalizationVersion: u.NormalizationVersion,
		Raw:                  raw,
		Cumulative:           cumulative,
		CreatedAt:            s.now(),
	}
	return tx.InsertUsage(ctx, usage)
}
