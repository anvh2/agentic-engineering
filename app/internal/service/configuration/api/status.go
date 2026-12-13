package configuration

// Status describes native executable discovery and login.
type Status struct {
	Name           string `json:"name"`
	Path           string `json:"path"`
	Version        string `json:"version"`
	Authentication string `json:"authentication"`
	State          string `json:"state"`
	Diagnostic     string `json:"diagnostic"`
	// Runtime says whether chat can actually run, layer by layer. State and
	// Authentication describe only the native CLI.
	Runtime Runtime `json:"runtime"`
}

// Runtime is the readiness of the ACP runtime a harness needs for chat. Ready
// is true only when the adapter is installed and has completed the ACP
// handshake with a compatible native CLI; execution is proven by the first turn.
type Runtime struct {
	Ready     bool  `json:"ready"`
	Adapter   Layer `json:"adapter"`
	Protocol  Layer `json:"protocol"`
	Execution Layer `json:"execution"`
}

// Layer is one step of readiness. State is an enum such as NOT_INSTALLED; Kind is a stable
// failure classification, empty when there is none.
type Layer struct {
	State      string `json:"state"`
	Diagnostic string `json:"diagnostic"`
	Kind       string `json:"kind"`
	Retryable  bool   `json:"retryable"`
	Version    string `json:"version"`
	Done       int64  `json:"done"`
	Total      int64  `json:"total"`
	// Action is what the UI can offer: INSTALL, RETRY, CONFIRM or empty.
	Action string `json:"action"`
	Notice string `json:"notice"`
}

// ModelOption is one model a native CLI offers the signed-in account. Value is
// what the CLI accepts as its model argument; "Default" lets the CLI choose.
type ModelOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// DefaultModel is the agent model value that delegates the choice to the CLI.
const DefaultModel = "Default"
