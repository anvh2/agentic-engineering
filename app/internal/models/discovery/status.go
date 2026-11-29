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
