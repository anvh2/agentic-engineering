package observability

import (
	"errors"
	"time"
)

// ErrConflictingReplay means a record's UID is already stored with different
// content. The store keeps the first row and refuses the second.
var ErrConflictingReplay = errors.New("same telemetry UID submitted with different content")

// Trace is one immutable execution-attempt anchor, not the authoritative
// runtime state. The later integration will record live status changes as
// additional events, without using DuckDB to govern acceptance or budget.
type Trace struct {
	UID          string
	TraceID      string
	ProjectUID   string
	IssueUID     string
	ExecutionUID string
	Attempt      int
	Name         string
	Status       TraceStatus
	StartedAt    time.Time
	EndedAt      *time.Time
	// ActiveUntil is the latest moment a span or span outcome of the trace
	// shows. It is set only for a trace listed as unfinalized, so a crashed
	// attempt can end where its record stops instead of when it was noticed.
	ActiveUntil *time.Time
}

// Span identifies one observed or explicitly inferred operation.
type Span struct {
	UID        string
	ParentUID  string
	Name       string
	Kind       string
	Status     SpanStatus
	Source     Source
	StartedAt  time.Time
	EndedAt    *time.Time
	DurationMS *int64
	Attributes map[string]string
}

// SpanOutcome finalizes one previously written span. Spans are immutable, so
// completion is recorded once and merged over the start record on read.
type SpanOutcome struct {
	UID        string
	SpanUID    string
	Status     SpanStatus
	EndedAt    time.Time
	DurationMS *int64
	Attributes map[string]string
}

// TraceOutcome finalizes one trace attempt.
type TraceOutcome struct {
	UID     string
	Status  TraceStatus
	EndedAt time.Time
}

// Event is a diagnostic marker attached to an existing span.
type Event struct {
	UID        string
	SpanUID    string
	Name       string
	OccurredAt time.Time
	Source     Source
	Attributes map[string]string
}

// SpanUsage attaches provider-reported or estimated tokens to exactly one model
// span. Nil values represent unknown measurements, not zero consumption.
type SpanUsage struct {
	UID                 string
	SpanUID             string
	Provider            string
	ProviderRequestID   string
	Model               string
	ObservedAt          time.Time
	UncachedInputTokens *int64
	CacheReadTokens     *int64
	CacheCreationTokens *int64
	OutputTokens        *int64
	ReasoningTokens     *int64
	CostMicroUSD        *int64
	CostKind            CostKind
}

// ContextComponent distinguishes discovery, injection, reuse, observed reads
// and skipped candidates; estimated counts are never native usage records.
type ContextComponent struct {
	UID             string
	SpanUID         string
	ComponentKey    string
	Kind            string
	Action          ContextAction
	LoadPolicy      string
	Version         string
	ContentSHA256   string
	ContentBytes    *int64
	EstimatedTokens *int64
	SelectionReason string
	OccurredAt      time.Time
	Source          Source
}

type ConfigurationSnapshot struct {
	UID         string
	Fingerprint string
	Metadata    map[string]string
	CapturedAt  time.Time
}

type BudgetSnapshot struct {
	UID                string
	Currency           string
	LimitMicroUSD      *int64
	KnownSpendMicroUSD *int64
	CoverageStatus     CoverageStatus
	RecordedAt         time.Time
}

// Batch is one atomic, replayable set of trace observations. Root spans must
// precede their children. Usage must reference model spans already in the batch
// or committed in an earlier batch.
type Batch struct {
	Agents         []TraceAgent
	Turns          []AgentTurn
	Knowledge      []KnowledgeAccess
	Acceptance     []AcceptanceEvidence
	Delivery       []DeliveryArtifact
	Trace          Trace
	Spans          []Span
	Events         []Event
	Usage          []SpanUsage
	Context        []ContextComponent
	Configurations []ConfigurationSnapshot
	Budgets        []BudgetSnapshot
	SpanOutcomes   []SpanOutcome
	TraceOutcome   *TraceOutcome
}
