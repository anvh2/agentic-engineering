package observability

import (
	"errors"
	"strings"
	"time"
)

var (
	ErrTraceNotFound     = errors.New("execution trace not found")
	ErrConflictingReplay = errors.New("same telemetry UID submitted with different content")
)

type TraceStatus string

const (
	TraceStatusRunning     TraceStatus = "RUNNING"
	TraceStatusSucceeded   TraceStatus = "SUCCEEDED"
	TraceStatusFailed      TraceStatus = "FAILED"
	TraceStatusStopped     TraceStatus = "STOPPED"
	TraceStatusInterrupted TraceStatus = "INTERRUPTED"
)

type SpanStatus string

const (
	SpanStatusRunning     SpanStatus = "RUNNING"
	SpanStatusSucceeded   SpanStatus = "SUCCEEDED"
	SpanStatusFailed      SpanStatus = "FAILED"
	SpanStatusStopped     SpanStatus = "STOPPED"
	SpanStatusUnavailable SpanStatus = "UNAVAILABLE"
)

type Source string

const (
	SourceAeRuntime     Source = "AE_RUNTIME"
	SourceNativeHarness Source = "NATIVE_HARNESS"
	SourceInferred      Source = "INFERRED"
)

type CostKind string

const (
	CostKindReported  CostKind = "REPORTED"
	CostKindEstimated CostKind = "ESTIMATED"
	CostKindUnknown   CostKind = "UNKNOWN"
)

type ContextAction string

const (
	ContextActionAvailable ContextAction = "AVAILABLE"
	ContextActionSelected  ContextAction = "SELECTED"
	ContextActionInjected  ContextAction = "INJECTED"
	ContextActionReused    ContextAction = "REUSED"
	ContextActionRead      ContextAction = "READ"
	ContextActionSkipped   ContextAction = "SKIPPED"
	ContextActionRetrieved ContextAction = "RETRIEVED"
)

type CoverageStatus string

const (
	CoverageStatusComplete    CoverageStatus = "COMPLETE"
	CoverageStatusPartial     CoverageStatus = "PARTIAL"
	CoverageStatusUnavailable CoverageStatus = "UNAVAILABLE"
)

const ProviderAgentMock = "AGENTMOCK"

type Trace struct {
	UID           string
	TraceID       string
	ProjectID     int64
	IssueID       int64
	AttemptID     int64
	AttemptNumber int
	Name          string
	Status        TraceStatus
	StartedAt     time.Time
	EndedAt       *time.Time
	ActiveUntil   *time.Time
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
	Harness             string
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

type SpanOutcome struct {
	SpanUID    string
	Status     SpanStatus
	EndedAt    time.Time
	DurationMS *int64
	Attributes map[string]string
}

type TraceOutcome struct {
	Status  TraceStatus
	EndedAt time.Time
}

type Batch struct {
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
	Trace     Trace
	Finalized bool
	SpanCount int64
	Usage     UsageTotals
}

type TraceDetail struct {
	Summary        TraceSummary
	Spans          []Span
	Events         []Event
	Usage          []SpanUsage
	Context        []ContextComponent
	Configurations []ConfigurationSnapshot
	Budgets        []BudgetSnapshot
	Truncated      []string
}

type ResumePoint struct {
	Trace    Trace
	Ordinals map[string]int
}

type IssueState struct {
	Key, Title, Phase  string
	Active             bool
	AwaitingReview     bool
	Attempt            int
	Assignee, Reviewer string
	Repositories       int
}

type TurnUsageSummary struct {
	Harness       string `json:"harness"`
	Model         string `json:"model"`
	UncachedInput *int64 `json:"uncached_input"`
	CacheRead     *int64 `json:"cache_read"`
	CacheWrite    *int64 `json:"cache_write"`
	Output        *int64 `json:"output"`
	Reasoning     *int64 `json:"reasoning"`
	CostMicroUSD  *int64 `json:"cost_micro_usd"`
	CostKind      string `json:"cost_kind"`
	PeakContext   *int64 `json:"peak_context"`
	Coverage      string `json:"coverage"`
}

var prohibitedText = []string{"bearer ", "-----begin ", "api_key=", "password=", "access_token=", "sk-ant-", "ghp_", "github_pat_"}

func ValidateText(value string) error {
	if len(value) > 512 || strings.ContainsAny(value, "\r\n\x00") {
		return errors.New("invalid telemetry text length or control character")
	}
	lower := strings.ToLower(value)
	for _, marker := range prohibitedText {
		if strings.Contains(lower, marker) {
			return errors.New("telemetry text contains prohibited content")
		}
	}
	return nil
}
