package desktop

import (
	"os"
	"path/filepath"

	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/team/doctor"
)

func (r *IssueRuntime) DiscoverSelectedWorkspaceMCP(name string) doctorapi.MCPInventory {
	home, err := os.UserHomeDir()
	if err != nil {
		return doctorapi.MCPInventory{
			Servers:  []doctorapi.MCPServer{},
			Warnings: []string{"User home unavailable"},
		}
	}
	discover := func(project string) doctorapi.MCPInventory { return doctor.DiscoverClaudeMCP(home, project) }
	switch name {
	case "CLAUDE":
	case "CODEX":
		discover = func(project string) doctorapi.MCPInventory { return doctor.DiscoverCodexMCP(codexHome(home), project) }
	default:
		return doctorapi.MCPInventory{
			Servers:  []doctorapi.MCPServer{},
			Warnings: []string{"Workspace MCP discovery is unsupported for this harness"},
		}
	}
	if path := r.selectedDoctorWorkspace(); path != "" {
		return discover(path)
	}
	result := discover("")
	result.Warnings = append(result.Warnings, "Selected project repository unavailable; showing global declarations only")
	return result
}

func (r *IssueRuntime) DiscoverSelectedWorkspaceSkills(name string) doctorapi.Inventory {
	home, err := os.UserHomeDir()
	if err != nil {
		return doctorapi.Inventory{Skills: []doctorapi.Skill{}, Warnings: []string{"User home unavailable"}}
	}
	path := r.selectedDoctorWorkspace()
	result := doctor.DiscoverSkills(home, path, name)
	if path == "" {
		result.Warnings = append(result.Warnings, "Selected project repository unavailable; showing global skills only")
	}
	return result
}

func (r *IssueRuntime) selectedDoctorWorkspace() string {
	settings, err := r.Settings()
	if err != nil || settings.ProjectID == nil {
		return ""
	}
	projects, err := r.ListProjects()
	if err != nil {
		return ""
	}
	for _, project := range projects {
		if project.ID != *settings.ProjectID || len(project.Repositories) == 0 {
			continue
		}
		path := project.Repositories[0].LocalPath
		if !filepath.IsAbs(path) {
			return ""
		}
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			return ""
		}
		return filepath.Clean(path)
	}
	return ""
}
