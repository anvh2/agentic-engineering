package observability

import "time"

// TurnUsageSummary preserves unknown usage counters as NULL rather than
// converting them into misleading zeros. Costs are API-equivalent estimates.
type TurnUsageSummary struct {
	Provider      string   `json:"provider"`
	Model         string   `json:"model"`
	UncachedInput *int64   `json:"uncachedInput"`
	CacheRead     *int64   `json:"cacheRead"`
	CacheWrite    *int64   `json:"cacheWrite"`
	Output        *int64   `json:"output"`
	Reasoning     *int64   `json:"reasoning"`
	CostUSD       *float64 `json:"costUsd"`
	CostKind      string   `json:"costKind"`
	// PeakContext is the largest input context one request of the turn carried
	// (uncached + cache read + cache write). Totals sum every request; the peak
	// is what the model held at once. Nil when unknown.
	PeakContext *int64 `json:"peakContext"`
	// Coverage says whether the row covers the whole turn: UsageCoverageComplete,
	// or UsageCoveragePartial for a lower bound (#125). Empty is read as complete.
	Coverage string `json:"coverage"`
}

// Usage coverage of one row.
const (
	UsageCoverageComplete = "COMPLETE"
	UsageCoveragePartial  = "PARTIAL"
)

// UsageRecord is one row of the usage table: a native turn's report for one
// model, with the provider's cumulative totals when it reports them.
type UsageRecord struct {
	TurnID string
	TurnUsageSummary
	NormalizationVersion int
	Raw                  string
	Cumulative           string
	CreatedAt            time.Time
}

// SpendTotals is the whole recorded spend of one objective. It is aggregated by
// the store, never by reading a bounded page of turns, so a long issue cannot
// silently lose its history. Costs are provider-reported API-equivalent
// estimates in micro-dollars; usage rows that reported no cost, and finished
// turns that recorded no usage row or only part of their usage (a PARTIAL row),
// are counted instead of treated as zero.
type SpendTotals struct {
	CostMicroUSD      int64 `json:"costMicroUsd"`
	ReportedRecords   int   `json:"reportedRecords"`
	UnreportedRecords int   `json:"unreportedRecords"`
	TurnsWithoutUsage int   `json:"turnsWithoutUsage"` // finished turns without complete usage
	TurnsCounted      int   `json:"turnsCounted"`
}
