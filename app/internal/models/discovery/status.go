package discovery

// Status describes native executable discovery and login.
type Status struct {
	Name           string `json:"name"`
	Path           string `json:"path"`
	Version        string `json:"version"`
	Authentication string `json:"authentication"`
	State          string `json:"state"`
	Diagnostic     string `json:"diagnostic"`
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
