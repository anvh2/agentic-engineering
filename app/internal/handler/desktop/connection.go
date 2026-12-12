package desktop

import (
	"context"
	"os"
	"path/filepath"

	"github.com/anvh2/agentic-engineering/app/internal/service/team/doctor"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	discovery "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
)

// AgentConnection exposes read-only native CLI diagnostics to the desktop.
type AgentConnection struct {
	session           *Session
	environmentHealth func() []doctor.Check
	dataDir, cacheDir string
	scan              func(context.Context, string, string) discovery.Status
	models            func(context.Context, string, string) ([]discovery.ModelOption, error)
	install           func(name string, consent bool) discovery.Layer
}

func NewAgentConnection(session *Session, scan func(context.Context, string, string) discovery.Status,
	models func(context.Context, string, string) ([]discovery.ModelOption, error),
	install func(name string, consent bool) discovery.Layer) *AgentConnection {
	return &AgentConnection{session: session, scan: scan, models: models, install: install}
}

// InstallAdapter starts the application-managed ACP adapter installation for a
// harness and returns at once with its progress; ScanAgent reports the rest.
// consent confirms a component whose licence review is still open. Calling it
// again retries a failed installation.
func (a *AgentConnection) InstallAdapter(name string, consent bool) (discovery.Layer, error) {
	if _, err := a.session.get(); err != nil {
		return discovery.Layer{}, err
	}
	if a.install == nil {
		return discovery.Layer{}, erp.IssueHarnessUnavailable
	}
	return a.install(name, consent), nil
}

// ListAgentModels returns the models the harness's own CLI offers the signed-in
// account, the same list its /model command shows. Default comes first.
func (a *AgentConnection) ListAgentModels(name, path string) ([]discovery.ModelOption, error) {
	ctx, err := a.session.get()
	if err != nil {
		return nil, err
	}
	listed, err := a.models(ctx, name, path)
	if err != nil {
		return nil, erp.IssueHarnessUnavailable
	}
	return listed, nil
}

func (a *AgentConnection) ScanAgent(name, path string) discovery.Status {
	ctx, err := a.session.get()
	if err != nil {
		return discovery.Status{
			Name:           name,
			State:          "Error",
			Authentication: "Unknown",
			Diagnostic:     "desktop is not ready",
		}
	}
	return a.scan(ctx, name, path)
}

// DiscoverUserSkills returns filesystem candidates without invoking a harness.
// Project discovery is deferred until a trusted workspace can be resolved.
func (a *AgentConnection) DiscoverUserSkills(name string) doctor.Inventory {
	home, err := os.UserHomeDir()
	if err != nil {
		return doctor.Inventory{Skills: []doctor.Skill{}, Warnings: []string{"Unable to resolve user home directory"}}
	}
	return doctor.DiscoverSkills(home, "", name)
}

// CheckEnvironment reports process-level diagnostics even before storage startup,
// when no desktop lifecycle context exists yet.
func (a *AgentConnection) CheckEnvironment() []doctor.Check {
	ctx, err := a.session.get()
	if err != nil {
		ctx = context.Background()
	}
	checks := doctor.Environment(ctx, a.dataDir, a.cacheDir)
	if a.environmentHealth != nil {
		for _, observed := range a.environmentHealth() {
			for i := range checks {
				if checks[i].Name == observed.Name {
					checks[i] = observed
					break
				}
			}
		}
	}
	return checks
}

// WithEnvironmentHealth wires the application-owned runtime health provider and
// the configured storage and cache locations at startup.
func WithEnvironmentHealth(a *AgentConnection, health func() []doctor.Check, dataDir, cacheDir string) *AgentConnection {
	a.environmentHealth = health
	a.dataDir, a.cacheDir = dataDir, cacheDir
	return a
}

// DiscoverUserMCP returns declared user servers without configuration secrets.
func (a *AgentConnection) DiscoverUserMCP(name string) doctor.MCPInventory {
	if name != "Claude" && name != "Codex" {
		return doctor.MCPInventory{Servers: []doctor.MCPServer{}, Warnings: []string{"Native MCP discovery is not implemented for this harness"}}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return doctor.MCPInventory{Servers: []doctor.MCPServer{}, Warnings: []string{"Unable to resolve user home directory"}}
	}
	if name == "Codex" {
		return doctor.DiscoverCodexMCP(codexHome(home), "")
	}
	return doctor.DiscoverClaudeMCP(home, "")
}

// codexHome is where Codex keeps its configuration: CODEX_HOME when it is an
// absolute path, otherwise ~/.codex.
func codexHome(home string) string {
	if dir := os.Getenv("CODEX_HOME"); filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(home, ".codex")
}

// DiscoverUserPlugins returns installed declarations, not effective plugin state.
func (a *AgentConnection) DiscoverUserPlugins(name string) doctor.PluginInventory {
	if name != "Claude" {
		return doctor.PluginInventory{Plugins: []doctor.Plugin{}, Warnings: []string{"Plugin discovery is not implemented for this harness"}}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return doctor.PluginInventory{Plugins: []doctor.Plugin{}, Warnings: []string{"Unable to resolve user home directory"}}
	}
	return doctor.DiscoverClaudePlugins(home)
}
