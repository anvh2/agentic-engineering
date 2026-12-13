package workflow

type Aggregate struct {
	Turns      int            `json:"turns"`
	Purposes   []PurposeCount `json:"purposes"`
	Finished   int            `json:"finished"`
	Reported   int            `json:"reported"`
	Partial    int            `json:"partial"`
	Input      int64          `json:"inputTokens"`
	CacheRead  int64          `json:"cacheRead"`
	CacheWrite int64          `json:"cacheWrite"`
	Output     int64          `json:"outputTokens"`
}

type PurposeCount struct {
	Purpose string `json:"purpose"`
	Turns   int    `json:"turns"`
}

type Metrics struct {
	Current    Aggregate `json:"current"`
	Historical Aggregate `json:"historical"`
}
