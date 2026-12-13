package observability

const ProviderAgentMock = "AGENTMOCK"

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
	Agents         []TraceAgent
	Turns          []AgentTurn
	Knowledge      []KnowledgeAccess
	Acceptance     []AcceptanceEvidence
	Delivery       []DeliveryArtifact
	Configurations []ConfigurationSnapshot
	Budgets        []BudgetSnapshot
	Truncated      []string
}

type ResumePoint struct {
	Trace    Trace
	Agents   map[string]string
	Ordinals map[string]int
}
