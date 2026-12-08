package doctor

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
)

type MCPServer struct {
	Name string `json:"name"`
	Source string `json:"source"`
	Scope string `json:"scope"`
}

type MCPInventory struct {
	Servers []MCPServer `json:"servers"`
	Warnings []string `json:"warnings"`
}

// DiscoverClaudeMCP reads declarations only. It never returns command arguments,
// environment variables, URLs, tokens or other server configuration values.
func DiscoverClaudeMCP(home, project string) MCPInventory {
	result := MCPInventory{Servers: []MCPServer{}, Warnings: []string{}}
	read := func(path, source, scope string) {
		file, err := os.Open(path)
		if os.IsNotExist(err) { return }
		if err != nil {
			result.Warnings = append(result.Warnings, "Unable to read "+source+" MCP declarations")
			return
		}
		defer file.Close()
		const maxBytes = 4 << 20
		data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
		var config struct {
			Servers map[string]json.RawMessage `json:"mcpServers"`
            Projects map[string]struct { Servers map[string]json.RawMessage `json:"mcpServers"` } `json:"projects"`
		}
		if err != nil || len(data)>maxBytes || json.Unmarshal(data,&config)!=nil {
			result.Warnings=append(result.Warnings,"Invalid or oversized "+source+" MCP configuration")
			return
		}
		if source == "User" && project != "" {
            if entry, ok := config.Projects[filepath.Clean(project)]; ok {
                for name := range entry.Servers {
                    result.Servers = append(result.Servers, MCPServer{Name:name, Source:"User project configuration", Scope:"Local"})
                }
            }
        }
        for name := range config.Servers {
			result.Servers=append(result.Servers,MCPServer{Name:name,Source:source,Scope:scope})
		}
	}
	if home!="" { read(filepath.Join(home,".claude.json"),"User","Global") }
	if project!="" { read(filepath.Join(project,".mcp.json"),"Project","Local") }
	sort.Slice(result.Servers,func(i,j int)bool{
		if result.Servers[i].Name==result.Servers[j].Name {return result.Servers[i].Scope<result.Servers[j].Scope}
		return result.Servers[i].Name<result.Servers[j].Name
	})
	result.Warnings=append(result.Warnings,"Declared servers only; connection status, account connectors, managed settings and effective precedence are not verified")
	return result
}
