package observability

import (
	"errors"
	"time"
)

var ErrConflictingReplay = errors.New("same telemetry UID submitted with different content")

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
	ActiveUntil  *time.Time
}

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

type SpanOutcome struct {
	UID        string
	SpanUID    string
	Status     SpanStatus
	EndedAt    time.Time
	DurationMS *int64
	Attributes map[string]string
}

type TraceOutcome struct {
	UID     string
	Status  TraceStatus
	EndedAt time.Time
}

type Event struct {
	UID        string
	SpanUID    string
	Name       string
	OccurredAt time.Time
	Source     Source
	Attributes map[string]string
}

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
