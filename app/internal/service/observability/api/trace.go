package observability

import (
	"errors"
	"time"

	observabilitymodel "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

var ErrTraceNotFound = errors.New("execution trace not found")

var ErrConflictingReplay = errors.New("same telemetry UID submitted with different content")

type SpanOutcome struct {
	UID        string
	SpanUID    string
	Status     observabilitymodel.SpanStatus
	EndedAt    time.Time
	DurationMS *int64
	Attributes map[string]string
}

type TraceOutcome struct {
	UID     string
	Status  observabilitymodel.TraceStatus
	EndedAt time.Time
}

type Batch struct {
	Agents         []observabilitymodel.TraceAgent
	Turns          []observabilitymodel.AgentTurn
	Knowledge      []observabilitymodel.KnowledgeAccess
	Acceptance     []observabilitymodel.AcceptanceEvidence
	Delivery       []observabilitymodel.DeliveryArtifact
	Trace          observabilitymodel.Trace
	Spans          []observabilitymodel.Span
	Events         []observabilitymodel.Event
	Usage          []observabilitymodel.SpanUsage
	Context        []observabilitymodel.ContextComponent
	Configurations []observabilitymodel.ConfigurationSnapshot
	Budgets        []observabilitymodel.BudgetSnapshot
	SpanOutcomes   []SpanOutcome
	TraceOutcome   *TraceOutcome
}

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

type TraceSummary struct {
	Trace     observabilitymodel.Trace
	Finalized bool
	SpanCount int64
	Usage     UsageTotals
}

type TraceDetail struct {
	Summary        TraceSummary
	Spans          []observabilitymodel.Span
	Events         []observabilitymodel.Event
	Usage          []observabilitymodel.SpanUsage
	Context        []observabilitymodel.ContextComponent
	Agents         []observabilitymodel.TraceAgent
	Turns          []observabilitymodel.AgentTurn
	Knowledge      []observabilitymodel.KnowledgeAccess
	Acceptance     []observabilitymodel.AcceptanceEvidence
	Delivery       []observabilitymodel.DeliveryArtifact
	Configurations []observabilitymodel.ConfigurationSnapshot
	Budgets        []observabilitymodel.BudgetSnapshot
	Truncated      []string
}

type ResumePoint struct {
	Trace    observabilitymodel.Trace
	Agents   map[string]string
	Ordinals map[string]int
}
