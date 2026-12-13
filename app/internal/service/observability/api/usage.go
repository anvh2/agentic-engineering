package observability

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
	PeakContext   *int64   `json:"peakContext"`
	Coverage      string   `json:"coverage"`
}

type SpendTotals struct {
	CostMicroUSD      int64 `json:"costMicroUsd"`
	ReportedRecords   int   `json:"reportedRecords"`
	UnreportedRecords int   `json:"unreportedRecords"`
	TurnsWithoutUsage int   `json:"turnsWithoutUsage"`
	TurnsCounted      int   `json:"turnsCounted"`
}
