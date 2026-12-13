package configuration

type Status struct {
	Name           string  `json:"name"`
	Path           string  `json:"path"`
	Version        string  `json:"version"`
	Authentication string  `json:"authentication"`
	State          string  `json:"state"`
	Diagnostic     string  `json:"diagnostic"`
	Runtime        Runtime `json:"runtime"`
}

type Runtime struct {
	Ready     bool  `json:"ready"`
	Adapter   Layer `json:"adapter"`
	Protocol  Layer `json:"protocol"`
	Execution Layer `json:"execution"`
}

type Layer struct {
	State      string `json:"state"`
	Diagnostic string `json:"diagnostic"`
	Kind       string `json:"kind"`
	Retryable  bool   `json:"retryable"`
	Version    string `json:"version"`
	Done       int64  `json:"done"`
	Total      int64  `json:"total"`
	Action     string `json:"action"`
	Notice     string `json:"notice"`
}

type ModelOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

const DefaultModel = "Default"
