package tracer

const (
	ReasonUnavailable = "STORAGE_UNAVAILABLE"
	ReasonNoTelemetry = "NO_TELEMETRY"
	ReasonNoAttempt   = "NO_SUCH_ATTEMPT"
)

const SchemaVersion = 2

type Persistence struct{ Dropped, Failed, Abandoned, Pending uint64 }

type Observability struct {
	State        string            `json:"state"`
	Reasons      []string          `json:"reasons"`
	Harnesses    map[string]string `json:"harnesses"`
	Admitted     uint64            `json:"admitted"`
	Rejected     uint64            `json:"rejected"`
	Duplicates   uint64            `json:"duplicates"`
	Uncorrelated uint64            `json:"uncorrelated"`
	Persisted    uint64            `json:"persisted"`
	Pending      uint64            `json:"pending"`
	Failed       uint64            `json:"failed"`
	Dropped      uint64            `json:"dropped"`
	Abandoned    uint64            `json:"abandoned"`
}

const (
	CompletenessComplete    = "COMPLETE"
	CompletenessPartial     = "PARTIAL"
	CompletenessUnavailable = "UNAVAILABLE"
)

type Completeness struct {
	Status  string   `json:"status"`
	Reasons []string `json:"reasons"`
}

const (
	OriginIssue = "ISSUE"
	OriginChat  = "CHAT"
)

type View struct {
	SchemaVersion int `json:"schemaVersion"`
	// Origin says what the trace records: an issue attempt or a direct chat
	// conversation. Chat is set only for a chat trace; its Issue is empty
	// apart from the conversation title, and no issue exists for it.
	Origin    string           `json:"origin"`
	Chat      *ChatInfo        `json:"chat,omitempty"`
	Available bool             `json:"available"`
	Reason    string           `json:"reason"`
	Issue     IssueInfo        `json:"issue"`
	Attempts  []AttemptSummary `json:"attempts"`
	Attempt   *Attempt         `json:"attempt"`
	Pipeline  *Observability   `json:"pipeline"`
}

type IssueInfo struct {
	ID              int64  `json:"id"`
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
	CostMicroUSD        *int64 `json:"costMicroUsd"`
	CostCoverage        string `json:"costCoverage"`
	Simulated           bool   `json:"simulated"`
}

type TokenCoverage struct {
	Covered int    `json:"covered"`
	Turns   int    `json:"turns"`
	Status  string `json:"status"`
}

type Attempt struct {
	AttemptSummary
	TokenCoverage  TokenCoverage   `json:"tokenCoverage"`
	TraceID        string          `json:"traceId"`
	Spans          []Span          `json:"spans"`
	Events         []Event         `json:"events"`
	Usage          []Usage         `json:"usage"`
	Context        []ContextItem   `json:"context"`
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
	Harness             string `json:"harness"`
	Model               string `json:"model"`
	UncachedInputTokens *int64 `json:"uncachedInputTokens"`
	CacheReadTokens     *int64 `json:"cacheReadTokens"`
	CacheCreationTokens *int64 `json:"cacheCreationTokens"`
	OutputTokens        *int64 `json:"outputTokens"`
	ReasoningTokens     *int64 `json:"reasoningTokens"`
	CostMicroUSD        *int64 `json:"costMicroUsd"`
	CostKind            string `json:"costKind"`
	Simulated           bool   `json:"simulated"`
}

type ContextItem struct {
	ID              string `json:"id"`
	SpanID          string `json:"spanId"`
	Key             string `json:"key"`
	Kind            string `json:"kind"`
	Action          string `json:"action"`
	LoadPolicy      string `json:"loadPolicy"`
	Bytes           *int64 `json:"bytes"`
	EstimatedTokens *int64 `json:"estimatedTokens"`
	Reason          string `json:"reason"`
	Source          string `json:"source"`
}

type Configuration struct {
	ID          string            `json:"id"`
	Fingerprint string            `json:"fingerprint"`
	Metadata    map[string]string `json:"metadata"`
}

type Budget struct {
	Currency      string `json:"currency"`
	LimitMicroUSD *int64 `json:"limitMicroUsd"`
	Coverage      string `json:"coverage"`
	Enforcement   string `json:"enforcement"`
}

// ChatInfo identifies the direct conversation a chat trace records.
type ChatInfo struct {
	ProjectID      int64  `json:"projectId"`
	AgentID        int64  `json:"agentId"`
	ConversationID int64  `json:"conversationId"`
	Agent          string `json:"agent"`
	Harness        string `json:"harness"`
	Title          string `json:"title"`
}

// ChatTraceSummary is one direct conversation in the trace explorer.
type ChatTraceSummary struct {
	Chat    ChatInfo       `json:"chat"`
	Summary AttemptSummary `json:"summary"`
}
