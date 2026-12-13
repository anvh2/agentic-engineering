// Package observability records what native turns cost: the usage rows every
// finished turn leaves behind, and the baseline arithmetic that turns a
// provider's session totals into one turn's share.
package observability

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/store"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	model "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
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

// regressedFrom reports whether a counter present in both reports went down:
// the native session's total restarted (a replaced thread, a reset), so the
// turn's share cannot be derived and since reports it unknown.
func (c usageCounters) regressedFrom(previous usageCounters) bool {
	down := func(now, then *int64) bool { return now != nil && then != nil && *now < *then }
	return down(c.UncachedInput, previous.UncachedInput) || down(c.CacheRead, previous.CacheRead) ||
		down(c.CacheWrite, previous.CacheWrite) || down(c.Output, previous.Output) || down(c.Reasoning, previous.Reasoning)
}

// RecordReport stores one turn's report, one row per model. A Claude report
// that carries the turn's proven tokens beside session totals (#125) is decided
// as a whole: its main model either confirms the totals against the session's
// earlier rows, or none of its totals can be trusted as this turn's.
func RecordReport(ctx context.Context, tx store.Tx, turnID string, report []agent.Usage, now time.Time) error {
	var claude *claudeTotals
	for _, u := range report {
		if u.Provider == agent.Claude && u.SessionCumulative && u.Turn != nil {
			decided, err := confirmClaudeTotals(ctx, tx, turnID, u)
			if err != nil {
				return err
			}
			claude = &decided
			break
		}
	}
	for _, u := range report {
		if err := recordUsage(ctx, tx, turnID, u, claude, now); err != nil {
			return err
		}
	}
	return nil
}

// RecordLost stores the usage of a turn the application lost, read afterwards
// from the harness's own record. The caller has established that the turn was
// interrupted and reported none. The counters are a lower bound
// (agent.Usage.Partial). Codex session totals become the baseline the session's
// next turn is measured against, so no token is counted twice; Claude counters
// are the turn's own and never a baseline.
func RecordLost(ctx context.Context, tx store.Tx, turnID string, report []agent.Usage, now time.Time) error {
	for _, usage := range report {
		if err := recordUsage(ctx, tx, turnID, usage, nil, now); err != nil {
			return err
		}
	}
	return nil
}

// claudeTotals is the decision on one Claude report of session totals.
type claudeTotals struct {
	// confirmed: the main model's totals minus the session's earlier usage are
	// exactly the turn's proven tokens, so the totals are the session's.
	confirmed bool
	// baseline is the main model's earlier usage the totals were checked against.
	baseline usageCounters
}

// confirmClaudeTotals checks a main model's session totals against the
// session's earlier rows for that model.
func confirmClaudeTotals(ctx context.Context, tx store.Tx, turnID string, u agent.Usage) (claudeTotals, error) {
	base, err := sessionBaseline(ctx, tx, turnID, u)
	if err != nil {
		return claudeTotals{}, err
	}
	share, t := countersOf(u).since(base), u.Turn
	confirmed := share.UncachedInput != nil && share.CacheRead != nil && share.CacheWrite != nil && share.Output != nil &&
		*share.UncachedInput == t.UncachedInput && *share.CacheRead == t.CacheRead &&
		*share.CacheWrite == t.CacheWrite && *share.Output == t.Output
	return claudeTotals{confirmed: confirmed, baseline: base}, nil
}

// sessionBaseline is what the session reported for this model before the
// turn: its latest confirmed total plus the per-turn rows recorded after it
// (a session's first turn, for example, reports its own counters).
// A partial row is a lower bound and is not added: a killed process never saved
// its tokens in the session, and when the session does hold them the totals do
// not match the turn's proven tokens and stay unconfirmed. An unknown counter
// leaves that counter without a baseline.
func sessionBaseline(ctx context.Context, tx store.Tx, turnID string, u agent.Usage) (usageCounters, error) {
	rows, err := tx.ListSessionUsage(ctx, turnID, string(u.Provider), u.Model)
	if err != nil {
		return usageCounters{}, err
	}
	zero := func() *int64 { var n int64; return &n }
	cost := 0.0
	base := usageCounters{
		UncachedInput: zero(),
		CacheRead:     zero(),
		CacheWrite:    zero(),
		Output:        zero(),
		Reasoning:     zero(),
		Cost:          &cost,
	}
	add := func(sum **int64, v *int64) {
		if *sum == nil || v == nil {
			*sum = nil
			return
		}
		n := **sum + *v
		*sum = &n
	}
	for _, r := range rows {
		if r.Cumulative != "" {
			var total usageCounters
			if err := json.Unmarshal([]byte(r.Cumulative), &total); err != nil {
				return usageCounters{}, err
			}
			base = total
			continue
		}
		if r.Coverage == model.UsageCoveragePartial {
			continue
		}
		add(&base.UncachedInput, r.UncachedInput)
		add(&base.CacheRead, r.CacheRead)
		add(&base.CacheWrite, r.CacheWrite)
		add(&base.Output, r.Output)
		add(&base.Reasoning, r.Reasoning)
		if base.Cost == nil || r.CostUSDEstimate == nil {
			base.Cost = nil
		} else {
			sum := *base.Cost + *r.CostUSDEstimate
			base.Cost = &sum
		}
	}
	return base, nil
}

// recordUsage stores one model's usage of the turn. Session totals are
// converted to the turn's share against the session's previous report for the
// same model. Work of an earlier turn that ended without a report is therefore
// counted in the next report. A Claude report decided by recordReport is
// charged only what it proves; whatever it cannot attribute leaves the row
// PARTIAL, with unknown counters rather than guessed ones.
func recordUsage(ctx context.Context, tx store.Tx, turnID string, u agent.Usage, claude *claudeTotals, now time.Time) error {
	share := countersOf(u)
	cumulative := ""
	coverage := model.UsageCoverageComplete
	if u.Partial {
		coverage = model.UsageCoveragePartial
	}
	switch {
	case u.Partial && !u.SessionCumulative:
		// A lower bound of the turn alone; never a baseline for the next turn.
	case u.SessionCumulative && claude != nil:
		encoded, err := json.Marshal(share)
		if err != nil {
			return err
		}
		switch {
		case !claude.confirmed:
			// The totals are not the session's (a compaction, for example, adds
			// a request the stream did not show). Only proven tokens are kept.
			share, coverage = usageCounters{}, model.UsageCoveragePartial
		case u.Turn != nil:
			share = share.since(claude.baseline)
			cumulative = string(encoded)
		default:
			// An auxiliary model of confirmed session totals.
			base, err := sessionBaseline(ctx, tx, turnID, u)
			if err != nil {
				return err
			}
			if share.regressedFrom(base) {
				coverage = model.UsageCoveragePartial
			}
			share, cumulative = share.since(base), string(encoded)
		}
		if t := u.Turn; t != nil {
			// The stream proved this turn's own tokens; they win over a
			// difference of totals.
			share.UncachedInput, share.CacheRead, share.CacheWrite, share.Output = &t.UncachedInput, &t.CacheRead, &t.CacheWrite, &t.Output
		}
	case u.SessionCumulative:
		// A partial session total is still the session's total at that point:
		// the next turn subtracts it, while this turn's share stays a lower
		// bound (PARTIAL).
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
			if share.regressedFrom(before) {
				// Unknown counters are never reported as a fully measured turn.
				coverage = model.UsageCoveragePartial
			}
			share = share.since(before)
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
	usage := model.Usage{
		TurnID:               &turnID,
		Provider:             string(u.Provider),
		Model:                u.Model,
		UncachedInput:        share.UncachedInput,
		CacheRead:            share.CacheRead,
		CacheWrite:           share.CacheWrite,
		Output:               share.Output,
		Reasoning:            share.Reasoning,
		CostUSDEstimate:      share.Cost,
		CostKind:             kind,
		NormalizationVersion: u.NormalizationVersion,
		Raw:                  raw,
		Cumulative:           cumulative,
		PeakContext:          u.PeakContext,
		Coverage:             coverage,
		CreatedAt:            now.Format(time.RFC3339Nano),
	}
	return tx.InsertUsage(ctx, usage)
}
