package tracer

// Reasons an attempt view is empty.
const (
	ReasonUnavailable = "STORAGE_UNAVAILABLE"
	ReasonNoTelemetry = "NO_TELEMETRY"
	ReasonNoAttempt   = "NO_SUCH_ATTEMPT"
)

// SchemaVersion changes whenever the view contract does.
const SchemaVersion = 2

// Persistence is what the recorder knows about one trace's writes. Pending
// fragments were accepted but are not yet committed.
type Persistence struct{ Dropped, Failed, Abandoned, Pending uint64 }

// Observability describes the telemetry pipeline itself, not one trace. It is
// how a degraded or absent pipeline becomes visible instead of silent.
type Observability struct {
	// State is ACTIVE, DEGRADED or UNAVAILABLE. DEGRADED means executions run
	// normally but some telemetry is not being collected; Reasons says which.
	State   string   `json:"state"`
	Reasons []string `json:"reasons"`
	// Providers says per harness whether provider telemetry is ENABLED or NOT_CONFIGURED.
	Providers map[string]string `json:"providers"`
	// Provider telemetry (OTLP) counters since this process started.
	Admitted     uint64 `json:"admitted"`
	Rejected     uint64 `json:"rejected"`
	Duplicates   uint64 `json:"duplicates"`
	Uncorrelated uint64 `json:"uncorrelated"`
	// Recorder counters since this process started.
	Persisted uint64 `json:"persisted"`
	Pending   uint64 `json:"pending"`
	Failed    uint64 `json:"failed"`
	Dropped   uint64 `json:"dropped"`
	Abandoned uint64 `json:"abandoned"`
}

// Telemetry completeness values.
const (
	CompletenessComplete    = "COMPLETE"
	CompletenessPartial     = "PARTIAL"
	CompletenessUnavailable = "UNAVAILABLE"
)

// Completeness says whether the stored trace can be read as the whole story.
// A partial trace always carries the reasons; it is never shown as complete.
type Completeness struct {
	Status  string   `json:"status"`
	Reasons []string `json:"reasons"`
}

type View struct {
	SchemaVersion int              `json:"schemaVersion"`
	Available     bool             `json:"available"`
	Reason        string           `json:"reason"`
	Issue         IssueInfo        `json:"issue"`
	Attempts      []AttemptSummary `json:"attempts"`
	Attempt       *Attempt         `json:"attempt"`
	// Pipeline is nil when the process has no telemetry pipeline to describe.
	Pipeline *Observability `json:"pipeline"`
}

type IssueInfo struct {
	ID              string `json:"id"`
	Key             string `json:"key"`
	Title           string `json:"title"`
	Phase           string `json:"phase"`
	Active          bool   `json:"active"`
	CurrentAttempt  int    `json:"currentAttempt"`
	Assignee        string `json:"assignee"`
	Reviewer        string `json:"reviewer"`
	RepositoryCount int    `json:"repositoryCount"`
}

type AttemptSummary struct {
	Attempt    int    `json:"attempt"`
	Status     string `json:"status"`
	Finalized  bool   `json:"finalized"`
	StartedAt  string `json:"startedAt"`
	EndedAt    string `json:"endedAt"`
	DurationMS *int64 `json:"durationMs"`
	SpanCount  int64  `json:"spanCount"`
	Totals     Totals `json:"totals"`
}

type Totals struct {
	Records             int64  `json:"records"`
	CostedRecords       int64  `json:"costedRecords"`
	UncachedInputTokens *int64 `json:"uncachedInputTokens"`
	CacheReadTokens     *int64 `json:"cacheReadTokens"`
	CacheCreationTokens *int64 `json:"cacheCreationTokens"`
	OutputTokens        *int64 `json:"outputTokens"`
	ReasoningTokens     *int64 `json:"reasoningTokens"`
	// CostMicroUSD is the sum of priced records only; see CostCoverage.
	CostMicroUSD *int64 `json:"costMicroUsd"`
	CostCoverage string `json:"costCoverage"` // COMPLETE, PARTIAL or UNAVAILABLE
	Simulated    bool   `json:"simulated"`    // AgentMock usage, never provider billing
}

// TokenCoverage says how many agent turns of an attempt have provider usage.
// Totals over a PARTIAL set are a lower bound, never the attempt's usage
// (AEP-08 Attempt 2 showed 8,153,346 tokens from the Codex turns alone).
type TokenCoverage struct {
	Covered int    `json:"covered"`
	Turns   int    `json:"turns"`
	Status  string `json:"status"` // COMPLETE, PARTIAL or UNAVAILABLE
}

type Attempt struct {
	AttemptSummary
	TokenCoverage  TokenCoverage   `json:"tokenCoverage"`
	TraceID        string          `json:"traceId"`
	Spans          []Span          `json:"spans"`
	Events         []Event         `json:"events"`
	Usage          []Usage         `json:"usage"`
	Context        []ContextItem   `json:"context"`
	Agents         []Agent         `json:"agents"`
	Turns          []Turn          `json:"turns"`
	Knowledge      []Access        `json:"knowledge"`
	Acceptance     []Acceptance    `json:"acceptance"`
	Delivery       []Delivery      `json:"delivery"`
	Configurations []Configuration `json:"configurations"`
	Budget         *Budget         `json:"budget"`
	Truncated      []string        `json:"truncated"`
	Completeness   Completeness    `json:"completeness"`
}

type Span struct {
	ID         string            `json:"id"`
	ParentID   string            `json:"parentId"`
	Name       string            `json:"name"`
	Kind       string            `json:"kind"`
	Status     string            `json:"status"`
	Source     string            `json:"source"`
	StartMS    int64             `json:"startMs"`
	DurationMS *int64            `json:"durationMs"`
	Attributes map[string]string `json:"attributes"`
}

type Event struct {
	ID         string            `json:"id"`
	SpanID     string            `json:"spanId"`
	Name       string            `json:"name"`
	AtMS       int64             `json:"atMs"`
	Source     string            `json:"source"`
	Attributes map[string]string `json:"attributes"`
}

type Usage struct {
	SpanID              string `json:"spanId"`
	Provider            string `json:"provider"`
	Model               string `json:"model"`
	UncachedInputTokens *int64 `json:"uncachedInputTokens"`
	CacheReadTokens     *int64 `json:"cacheReadTokens"`
	CacheCreationTokens *int64 `json:"cacheCreationTokens"`
	OutputTokens        *int64 `json:"outputTokens"`
	ReasoningTokens     *int64 `json:"reasoningTokens"`
	CostMicroUSD        *int64 `json:"costMicroUsd"`
	CostKind            string `json:"costKind"` // REPORTED, ESTIMATED or UNAVAILABLE
	Simulated           bool   `json:"simulated"`
}

type ContextItem struct {
	ID              string `json:"id"`
	SpanID          string `json:"spanId"`
	Key             string `json:"key"`
	Kind            string `json:"kind"`
	Action          string `json:"action"` // AVAILABLE, SELECTED, INJECTED or RETRIEVED
	LoadPolicy      string `json:"loadPolicy"`
	Bytes           *int64 `json:"bytes"`
	EstimatedTokens *int64 `json:"estimatedTokens"`
	Reason          string `json:"reason"`
	Source          string `json:"source"`
}

type Agent struct {
	ID      string `json:"id"`
	AgentID string `json:"agentId"`
	Role    string `json:"role"`
	Harness string `json:"harness"`
}

type Turn struct {
	ID         string `json:"id"`
	AgentID    string `json:"agentId"`
	SpanID     string `json:"spanId"`
	Ordinal    int    `json:"ordinal"`
	Phase      string `json:"phase"`
	Status     string `json:"status"`
	StartMS    int64  `json:"startMs"`
	DurationMS *int64 `json:"durationMs"`
}

type Access struct {
	TurnID    string `json:"turnId"`
	ContextID string `json:"contextId"`
}

type Acceptance struct {
	ID        string `json:"id"`
	SpanID    string `json:"spanId"`
	Criterion string `json:"criterion"`
	Verdict   string `json:"verdict"`
}

type Delivery struct {
	ID     string `json:"id"`
	SpanID string `json:"spanId"`
	Kind   string `json:"kind"`
	Ref    string `json:"ref"`
}

type Configuration struct {
	ID          string            `json:"id"`
	Fingerprint string            `json:"fingerprint"`
	Metadata    map[string]string `json:"metadata"`
}

// Budget is the historical snapshot. SQLite settings remain the only budget
// authority, and the budget only warns.
type Budget struct {
	Currency      string `json:"currency"`
	LimitMicroUSD *int64 `json:"limitMicroUsd"`
	Coverage      string `json:"coverage"`
	Enforcement   string `json:"enforcement"`
}
