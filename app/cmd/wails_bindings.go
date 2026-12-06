package cmd

import (
	"github.com/anvh2/agentic-engineering/app/internal/handler/desktop"
)

// Wails uses the concrete Go type's package name for the JavaScript namespace.
type AgentConnection struct{ *desktop.AgentConnection }
type KnowledgeSource struct{ *desktop.KnowledgeSource }
type HarnessConsole struct{ *desktop.HarnessConsole }
type IssueRuntime struct{ *desktop.IssueRuntime }
type DeliveryRuntime struct{ *desktop.DeliveryRuntime }
type ExecutionTracer struct{ *desktop.ExecutionTracer }

func wailsBindings(handlers desktopHandlers) []any {
	return []any{
		&AgentConnection{handlers.Connection},
		&KnowledgeSource{handlers.Knowledge},
		&HarnessConsole{handlers.Console},
		&IssueRuntime{handlers.Issues},
		&DeliveryRuntime{handlers.Deliveries},
		&ExecutionTracer{handlers.Tracer},
	}
}
