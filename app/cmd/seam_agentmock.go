//go:build agentmock

package cmd

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
)

// This file exists only in builds made with -tags agentmock, for acceptance
// runs of the desktop application. It replaces the native agent processes and
// nothing else: SQLite, MCP, worktrees, the runner and the UI stay real.

var mockAdapters []collaboration.Adapter

// UseMockAgents installs the adapters that stand in for the native CLIs.
func UseMockAgents(adapters ...collaboration.Adapter) { mockAdapters = adapters }

func nativeAdapters() []collaboration.Adapter { return mockAdapters }

// persistentClaude and persistentCodex are absent in mock builds: the mock
// adapters stand in for the whole native transport, so there is no process to
// keep alive.
func persistentClaude(*core.Service) collaboration.Adapter { return nil }

func persistentCodex(*core.Service) collaboration.Adapter { return nil }

func harnessResolver(*nativeTeam) func(context.Context, string, string) (agent.Binary, string, error) {
	return func(_ context.Context, harness, model string) (agent.Binary, string, error) {
		kind := agent.Claude
		if harness == team.HarnessCodex {
			kind = agent.Codex
		}
		if model == "Default" {
			model = ""
		}
		return agent.Binary{Kind: kind, Path: "/mock/" + string(kind), Version: "agentmock"}, model, nil
	}
}
