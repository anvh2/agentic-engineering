package team

type Skill struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Scope  string `json:"scope"`
	Path   string `json:"path"`
}

type Inventory struct {
	Skills   []Skill  `json:"skills"`
	Warnings []string `json:"warnings"`
}

type Check struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail"`
	Action string `json:"action"`
}

// Evidence levels for MCP and plugin discovery. A declaration read from a file
// proves only that something is configured; the native CLI adds enabled and
// connection state.
const (
	OriginNative = "native"
	OriginFile   = "file"

	StateEnabled    = "enabled"
	StateDisabled   = "disabled"
	StateUnverified = "unverified"

	ConnectionConnected  = "connected"
	ConnectionFailed     = "failed"
	ConnectionNeedsAuth  = "needs authentication"
	ConnectionPending    = "pending approval"
	ConnectionDisabled   = "disabled"
	ConnectionUnverified = "unverified"
)

type MCPServer struct {
	Name       string `json:"name"`
	Source     string `json:"source"`
	Scope      string `json:"scope"`
	Enabled    string `json:"enabled"`
	Connection string `json:"connection"`
	Origin     string `json:"origin"`
}

type MCPInventory struct {
	Servers  []MCPServer `json:"servers"`
	Warnings []string    `json:"warnings"`
}

type Plugin struct {
	Name    string `json:"name"`
	Scope   string `json:"scope"`
	Version string `json:"version,omitempty"`
	Enabled string `json:"enabled"`
	Origin  string `json:"origin"`
}

type PluginInventory struct {
	Plugins  []Plugin `json:"plugins"`
	Warnings []string `json:"warnings"`
}
