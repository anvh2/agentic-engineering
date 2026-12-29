package doctor

import (
	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
)

// mcpProvider is what differs between harnesses when listing MCP servers.
type mcpProvider struct {
	binary          string
	args            []string
	declaredWarning string
	nativeWarning   string
	declared        func(Request) doctorapi.MCPInventory
	parse           func(out []byte) ([]doctorapi.MCPServer, error)
	// unmatched names the origin of a native server that no file declares.
	unmatched func(name string) (source, scope string)
}

var mcpProviders = map[string]mcpProvider{
	"CLAUDE": claudeMCPProvider,
	"CODEX":  codexMCPProvider,
}

func (p mcpProvider) fallbackWarning(reason string) string {
	return "Native `" + p.binary + " mcp list` unavailable (" + reason + "); showing declared configuration only"
}

// mergeMCP combines native servers with file declarations by name. Native
// state wins; a server only the files declare stays listed as configured but
// unverified, and a native server no file declares takes its origin from unmatched.
func mergeMCP(native, declared []doctorapi.MCPServer, unmatched func(string) (string, string)) []doctorapi.MCPServer {
	declaredByName := make(map[string]doctorapi.MCPServer, len(declared))
	for _, server := range declared {
		if _, seen := declaredByName[server.Name]; !seen {
			declaredByName[server.Name] = server
		}
	}
	merged := make([]doctorapi.MCPServer, 0, len(native)+len(declared))
	listed := make(map[string]bool, len(native))
	for _, server := range native {
		if file, ok := declaredByName[server.Name]; ok {
			server.Source, server.Scope = file.Source, file.Scope
		} else {
			server.Source, server.Scope = unmatched(server.Name)
		}
		listed[server.Name] = true
		merged = append(merged, server)
	}
	for _, server := range declared {
		if !listed[server.Name] {
			merged = append(merged, server)
		}
	}
	sortServers(merged)
	return merged
}
