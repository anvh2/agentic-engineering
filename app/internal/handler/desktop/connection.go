package desktop

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/models/discovery"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// AgentConnection exposes read-only native CLI diagnostics to the desktop.
type AgentConnection struct {
	session *Session
	scan    func(context.Context, string, string) discovery.Status
	models  func(context.Context, string, string) ([]discovery.ModelOption, error)
}

func NewAgentConnection(session *Session, scan func(context.Context, string, string) discovery.Status,
	models func(context.Context, string, string) ([]discovery.ModelOption, error)) *AgentConnection {
	return &AgentConnection{session: session, scan: scan, models: models}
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
