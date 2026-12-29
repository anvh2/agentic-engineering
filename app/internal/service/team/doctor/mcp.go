package doctor

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
)

const (
	claudeDeclaredWarning = "Declared servers only; connection status, account connectors, managed settings and effective precedence are not verified"
	codexDeclaredWarning  = "Declared servers only; connection status, profiles, trust of project configuration and effective precedence are not verified"
)

// declaredMCP describes a server found only in a configuration file: it is
// configured, but neither its enabled state nor its connection was observed.
func declaredMCP(name, source, scope string) doctorapi.MCPServer {
	return doctorapi.MCPServer{
		Name: name, Source: source, Scope: scope,
		Enabled: doctorapi.StateUnverified, Connection: doctorapi.ConnectionUnverified, Origin: doctorapi.OriginFile,
	}
}

func DiscoverClaudeMCP(home, project string) doctorapi.MCPInventory {
	result := doctorapi.MCPInventory{Servers: []doctorapi.MCPServer{}, Warnings: []string{}}
	read := func(path, source, scope string) {
		file, err := os.Open(path)
		if os.IsNotExist(err) {
			return
		}
		if err != nil {
			result.Warnings = append(result.Warnings, "Unable to read "+source+" MCP declarations")
			return
		}
		defer file.Close()
		const maxBytes = 4 << 20
		data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
		var config struct {
			Servers  map[string]json.RawMessage `json:"mcpServers"`
			Projects map[string]struct {
				Servers map[string]json.RawMessage `json:"mcpServers"`
			} `json:"projects"`
		}
		if err != nil || len(data) > maxBytes || json.Unmarshal(data, &config) != nil {
			result.Warnings = append(result.Warnings, "Invalid or oversized "+source+" MCP configuration")
			return
		}
		if source == "User" && project != "" {
			if entry, ok := config.Projects[filepath.Clean(project)]; ok {
				for name := range entry.Servers {
					result.Servers = append(result.Servers, declaredMCP(name, "User project configuration", "Local"))
				}
			}
		}
		for name := range config.Servers {
			result.Servers = append(result.Servers, declaredMCP(name, source, scope))
		}
	}
	if home != "" {
		read(filepath.Join(home, ".claude.json"), "User", "Global")
	}
	if project != "" {
		read(filepath.Join(project, ".mcp.json"), "Project", "Local")
	}
	sortServers(result.Servers)
	result.Warnings = append(result.Warnings, claudeDeclaredWarning)
	return result
}

func sortServers(servers []doctorapi.MCPServer) {
	sort.Slice(servers, func(i, j int) bool {
		if servers[i].Name == servers[j].Name {
			return servers[i].Scope < servers[j].Scope
		}
		return servers[i].Name < servers[j].Name
	})
}

var (
	codexServerTable = regexp.MustCompile(`^\[\s*mcp_servers\s*\.\s*("(?:[^"\\]|\\.)*"|'[^']*'|[A-Za-z0-9_-]+)\s*[.\]]`)
	codexServerKey   = regexp.MustCompile(`^("(?:[^"\\]|\\.)*"|'[^']*'|[A-Za-z0-9_-]+)\s*[.=]`)
)

func DiscoverCodexMCP(codexHome, project string) doctorapi.MCPInventory {
	result := doctorapi.MCPInventory{Servers: []doctorapi.MCPServer{}, Warnings: []string{}}
	read := func(path, source, scope string) {
		file, err := os.Open(path)
		if os.IsNotExist(err) {
			return
		}
		if err != nil {
			result.Warnings = append(result.Warnings, "Unable to read "+source+" MCP declarations")
			return
		}
		defer file.Close()
		const maxBytes = 4 << 20
		data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
		if err != nil || len(data) > maxBytes {
			result.Warnings = append(result.Warnings, "Invalid or oversized "+source+" MCP configuration")
			return
		}
		seen := map[string]bool{}
		inServers := false
		lines := bufio.NewScanner(bytes.NewReader(data))
		lines.Buffer(make([]byte, 0, 64<<10), maxBytes)
		for lines.Scan() {
			line := strings.TrimSpace(lines.Text())
			var match []string
			if strings.HasPrefix(line, "[") {
				inServers = strings.ReplaceAll(line, " ", "") == "[mcp_servers]"
				match = codexServerTable.FindStringSubmatch(line)
			} else if inServers {
				match = codexServerKey.FindStringSubmatch(line)
			}
			if match == nil {
				continue
			}
			name := match[1]
			if strings.HasPrefix(name, "'") {
				name = strings.Trim(name, "'")
			} else if strings.HasPrefix(name, `"`) {
				if name, err = strconv.Unquote(name); err != nil {
					continue
				}
			}
			if name == "" || len(name) > 128 || seen[name] {
				continue
			}
			seen[name] = true
			result.Servers = append(result.Servers, declaredMCP(name, source, scope))
		}
		if lines.Err() != nil {
			result.Warnings = append(result.Warnings, "Invalid or oversized "+source+" MCP configuration")
		}
	}
	if codexHome != "" {
		read(filepath.Join(codexHome, "config.toml"), "User", "Global")
	}
	if project != "" {
		read(filepath.Join(project, ".codex", "config.toml"), "Project", "Local")
	}
	sortServers(result.Servers)
	result.Warnings = append(result.Warnings, codexDeclaredWarning)
	return result
}
