package doctor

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

type MCPServer struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Scope  string `json:"scope"`
}

type MCPInventory struct {
	Servers  []MCPServer `json:"servers"`
	Warnings []string    `json:"warnings"`
}

type Plugin struct {
	Name  string `json:"name"`
	Scope string `json:"scope"`
}

type PluginInventory struct {
	Plugins  []Plugin `json:"plugins"`
	Warnings []string `json:"warnings"`
}
