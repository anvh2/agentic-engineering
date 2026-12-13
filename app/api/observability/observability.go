package observability

type SpendTotals struct {
	CostMicroUSD      int64 `json:"cost_micro_usd"`
	ReportedRecords   int   `json:"reported_records"`
	UnreportedRecords int   `json:"unreported_records"`
	TurnsCounted      int   `json:"turns_counted"`
	TurnsWithoutUsage int   `json:"turns_without_usage"`
}
