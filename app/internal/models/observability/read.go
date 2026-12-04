package observability

import "context"

// ProviderAgentMock identifies simulated usage. It is never provider billing.
const ProviderAgentMock = "AGENTMOCK"

// UsageTotals aggregates stored usage. A nil total means no record reported
// that measurement; it is never a zero. Simulated is true when any aggregated
// record came from AgentMock.
type UsageTotals struct {
	Records             int64
	CostedRecords       int64
	UncachedInputTokens *int64
	CacheReadTokens     *int64
	CacheCreationTokens *int64
	OutputTokens        *int64
	ReasoningTokens     *int64
	CostMicroUSD        *int64
	Simulated           bool
}

// TraceSummary is a trace anchor with its finalization merged in. Trace.Status
// is RUNNING until an outcome exists; Finalized says whether one does.
type TraceSummary struct {
	Trace     Trace
	Finalized bool
	SpanCount int64
	Usage     UsageTotals
}

// TraceDetail is the complete bounded read model for one attempt. Truncated
// names every list that reached its bound; the UI must say so.
type TraceDetail struct {
	Summary        TraceSummary
	Spans          []Span
	Events         []Event
	Usage          []Usage
	Context        []ContextComponent
	Agents         []TraceAgent
	Turns          []AgentTurn
	Knowledge      []KnowledgeAccess
	Acceptance     []AcceptanceEvidence
	Delivery       []DeliveryArtifact
	Configurations []ConfigurationSnapshot
	Budgets        []BudgetSnapshot
	Truncated      []string
}

// Reader is the storage-neutral query contract used by the application
// service. Implementations return honest empty results, never synthetic data.
type Reader interface {
	// ListTraces returns attempts of one issue, oldest attempt first.
	ListTraces(ctx context.Context, issueUID string, limit int) ([]TraceSummary, error)
	// GetTrace returns ErrTraceNotFound when no telemetry exists.
	GetTrace(ctx context.Context, executionUID string, attempt int) (TraceDetail, error)
}

// ResumePoint is what a new process needs to continue a persisted attempt
// without colliding with what an earlier process already wrote.
type ResumePoint struct {
	Trace    Trace             // the stored anchor, byte for byte
	Agents   map[string]string // agent UID -> trace agent snapshot UID
	Ordinals map[string]int    // snapshot UID -> highest turn ordinal
}
