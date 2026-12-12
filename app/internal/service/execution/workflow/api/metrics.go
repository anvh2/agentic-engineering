package workflow

// Aggregate totals the runs of one scope of an execution. Tokens are what the
// providers reported; Finished counts the turns that ended and Reported those of
// them that carried a usage record, so a partial total says what it covers.
type Aggregate struct {
	Turns      int            `json:"turns"`
	Purposes   []PurposeCount `json:"purposes"`
	Finished   int            `json:"finished"`
	Reported   int            `json:"reported"`    // finished turns with complete usage
	Partial    int            `json:"partial"`     // finished turns with only part of their usage
	Input      int64          `json:"inputTokens"` // includes cache reads and writes
	CacheRead  int64          `json:"cacheRead"`
	CacheWrite int64          `json:"cacheWrite"`
	Output     int64          `json:"outputTokens"`
}

// PurposeCount is the number of turns that served one purpose, in first-seen order.
type PurposeCount struct {
	Purpose string `json:"purpose"`
	Turns   int    `json:"turns"`
}

// Metrics separates the current attempt from the attempts before it. The runs,
// commands and activity of earlier attempts stay in the view as evidence; only
// the totals are scoped. The backend owns this definition so that every
// projection (summary, sidebar, report) reports the same numbers.
type Metrics struct {
	Current    Aggregate `json:"current"`
	Historical Aggregate `json:"historical"`
}
