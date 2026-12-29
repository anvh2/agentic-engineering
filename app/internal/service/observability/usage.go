package observability

import (
	"context"
	"math"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type Service interface {
	Report(ctx context.Context, turnID int64, report []agent.Usage) error
	Lost(ctx context.Context, turnID int64, report []agent.Usage) error
}

type Store interface {
	SaveUsage(ctx context.Context, usage models.Usage) error
	SessionUsage(ctx context.Context, turnID int64, harness models.Harness, model string) ([]models.Usage, error)
}

type service struct {
	store Store
	log   logr.Logger
}

func New(store Store, log logr.Logger) Service {
	return &service{store: store, log: log}
}

type claudeTotals struct {
	confirmed bool
	baseline  models.UsageCounters
}

func (s *service) Report(ctx context.Context, turnID int64, report []agent.Usage) error {
	logger := s.log.WithName("Observability.Report").WithValues("turn_id", turnID)
	var claude *claudeTotals
	for _, u := range report {
		if u.Provider == agent.Claude && u.SessionCumulative && u.Turn != nil {
			base, err := s.sessionBaseline(ctx, turnID, u)
			if err != nil {
				logger.Error(err, "Store.SessionUsage")
				return err
			}
			decided := confirmClaudeTotals(u, base)
			claude = &decided
			break
		}
	}
	for _, u := range report {
		err := s.record(ctx, turnID, u, claude)
		if err != nil {
			logger.Error(err, "record usage", "harness", u.Provider)
			return err
		}
	}
	return nil
}

func (s *service) Lost(ctx context.Context, turnID int64, report []agent.Usage) error {
	logger := s.log.WithName("Observability.Lost").WithValues("turn_id", turnID)
	for _, u := range report {
		err := s.record(ctx, turnID, u, nil)
		if err != nil {
			logger.Error(err, "record usage", "harness", u.Provider)
			return err
		}
	}
	return nil
}

func microUSD(cost *float64) *int64 {
	if cost == nil {
		return nil
	}
	n := int64(math.Round(*cost * 1e6))
	return &n
}

func countersOf(u agent.Usage) models.UsageCounters {
	return models.UsageCounters{
		UncachedInput: u.UncachedInput,
		CacheRead:     u.CacheRead,
		CacheWrite:    u.CacheWrite,
		Output:        u.Output,
		Reasoning:     u.Reasoning,
		CostMicroUSD:  microUSD(u.CostUSDEstimate),
	}
}

func since(c, previous models.UsageCounters) models.UsageCounters {
	sub := func(now, then *int64) *int64 {
		if now == nil || then == nil || *now < *then {
			return nil
		}
		n := *now - *then
		return &n
	}
	return models.UsageCounters{
		UncachedInput: sub(c.UncachedInput, previous.UncachedInput),
		CacheRead:     sub(c.CacheRead, previous.CacheRead),
		CacheWrite:    sub(c.CacheWrite, previous.CacheWrite),
		Output:        sub(c.Output, previous.Output),
		Reasoning:     sub(c.Reasoning, previous.Reasoning),
		CostMicroUSD:  sub(c.CostMicroUSD, previous.CostMicroUSD),
	}
}

func regressedFrom(c, previous models.UsageCounters) bool {
	down := func(now, then *int64) bool { return now != nil && then != nil && *now < *then }
	return down(c.UncachedInput, previous.UncachedInput) || down(c.CacheRead, previous.CacheRead) ||
		down(c.CacheWrite, previous.CacheWrite) || down(c.Output, previous.Output) || down(c.Reasoning, previous.Reasoning)
}

func confirmClaudeTotals(u agent.Usage, base models.UsageCounters) claudeTotals {
	share, t := since(countersOf(u), base), u.Turn
	confirmed := share.UncachedInput != nil && share.CacheRead != nil && share.CacheWrite != nil && share.Output != nil &&
		*share.UncachedInput == t.UncachedInput && *share.CacheRead == t.CacheRead &&
		*share.CacheWrite == t.CacheWrite && *share.Output == t.Output
	return claudeTotals{confirmed: confirmed, baseline: base}
}

func (s *service) sessionBaseline(ctx context.Context, turnID int64, u agent.Usage) (models.UsageCounters, error) {
	rows, err := s.store.SessionUsage(ctx, turnID, models.Harness(u.Provider), u.Model)
	if err != nil {
		return models.UsageCounters{}, err
	}
	zero := func() *int64 { var n int64; return &n }
	base := models.UsageCounters{
		UncachedInput: zero(),
		CacheRead:     zero(),
		CacheWrite:    zero(),
		Output:        zero(),
		Reasoning:     zero(),
		CostMicroUSD:  zero(),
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
		if r.Metadata.Cumulative != nil {
			base = *r.Metadata.Cumulative
			continue
		}
		if r.Coverage == models.UsageCoveragePartial {
			continue
		}
		add(&base.UncachedInput, r.UncachedInput)
		add(&base.CacheRead, r.CacheRead)
		add(&base.CacheWrite, r.CacheWrite)
		add(&base.Output, r.Output)
		add(&base.Reasoning, r.Reasoning)
		add(&base.CostMicroUSD, r.CostMicroUSD)
	}
	return base, nil
}

func (s *service) previousCumulative(ctx context.Context, turnID int64, u agent.Usage) (*models.UsageCounters, error) {
	rows, err := s.store.SessionUsage(ctx, turnID, models.Harness(u.Provider), u.Model)
	if err != nil {
		return nil, err
	}
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].Metadata.Cumulative != nil {
			return rows[i].Metadata.Cumulative, nil
		}
	}
	return nil, nil
}

func (s *service) record(ctx context.Context, turnID int64, u agent.Usage, claude *claudeTotals) error {
	share := countersOf(u)
	var cumulative *models.UsageCounters
	coverage := models.UsageCoverageComplete
	if u.Partial {
		coverage = models.UsageCoveragePartial
	}
	switch {
	case u.Partial && !u.SessionCumulative:
	case u.SessionCumulative && claude != nil:
		total := share
		switch {
		case !claude.confirmed:
			share, coverage = models.UsageCounters{}, models.UsageCoveragePartial
		case u.Turn != nil:
			share = since(share, claude.baseline)
			cumulative = &total
		default:
			base, err := s.sessionBaseline(ctx, turnID, u)
			if err != nil {
				return err
			}
			if regressedFrom(share, base) {
				coverage = models.UsageCoveragePartial
			}
			share, cumulative = since(share, base), &total
		}
		if t := u.Turn; t != nil {
			share.UncachedInput, share.CacheRead, share.CacheWrite, share.Output = &t.UncachedInput, &t.CacheRead, &t.CacheWrite, &t.Output
		}
	case u.SessionCumulative:
		total := share
		cumulative = &total
		previous, err := s.previousCumulative(ctx, turnID, u)
		if err != nil {
			return err
		}
		if previous != nil {
			if regressedFrom(share, *previous) {
				coverage = models.UsageCoveragePartial
			}
			share = since(share, *previous)
		}
	}
	kind := models.UsageCostKindUnknown
	if share.CostMicroUSD != nil {
		kind = models.UsageCostKindEstimated
	}
	return s.store.SaveUsage(ctx, models.Usage{
		TurnID:               &turnID,
		Harness:              models.Harness(u.Provider),
		Model:                u.Model,
		UncachedInput:        share.UncachedInput,
		CacheRead:            share.CacheRead,
		CacheWrite:           share.CacheWrite,
		Output:               share.Output,
		Reasoning:            share.Reasoning,
		PeakContext:          u.PeakContext,
		CostMicroUSD:         share.CostMicroUSD,
		CostKind:             kind,
		Coverage:             coverage,
		NormalizationVersion: u.NormalizationVersion,
		Metadata:             models.UsageMetadata{Cumulative: cumulative, ContextWindow: u.ContextWindow},
	})
}
