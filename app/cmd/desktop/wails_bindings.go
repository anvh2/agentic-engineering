package main

import (
	"github.com/anvh2/agentic-engineering/app/internal/handler/desktop"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
)

// Wails uses the concrete Go type's package name for the JavaScript namespace.
type AgentConnection struct{ *desktop.AgentConnection }
type KnowledgeSource struct{ *desktop.KnowledgeSource }
type HarnessConsole struct{ *desktop.HarnessConsole }
type IssueRuntime struct{ *desktop.IssueRuntime }

type TeamSync desktop.TeamSync

func (r *IssueRuntime) SyncTeam(req TeamSync) []team.Rejection {
	return r.IssueRuntime.SyncTeam(desktop.TeamSync(req))
}

func wailsBindings(handlers desktopHandlers) []any {
	return []any{
		&AgentConnection{handlers.Connection},
		&KnowledgeSource{handlers.Knowledge},
		&HarnessConsole{handlers.Console},
		&IssueRuntime{handlers.Issues},
	}
}
