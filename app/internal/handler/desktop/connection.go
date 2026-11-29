package desktop

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/models/discovery"
)

// AgentConnection exposes read-only native CLI diagnostics to the desktop.
type AgentConnection struct {
	session *Session
	scan    func(context.Context, string, string) discovery.Status
}

func NewAgentConnection(session *Session, scan func(context.Context, string, string) discovery.Status) *AgentConnection {
	return &AgentConnection{session: session, scan: scan}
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
