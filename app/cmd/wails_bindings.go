package cmd

import (
	"github.com/anvh2/agentic-engineering/app/internal/handler/desktop"
)

type AgentConnection struct{ *desktop.AgentConnection }
type KnowledgeSource struct{ *desktop.KnowledgeSource }
type HarnessConsole struct{ *desktop.HarnessConsole }
type IssueRuntime struct{ *desktop.IssueRuntime }
type DeliveryRuntime struct{ *desktop.DeliveryRuntime }
type ExecutionTracer struct{ *desktop.ExecutionTracer }
type ProjectDocuments struct{ *desktop.ProjectDocuments }
type ProjectObjectives struct{ *desktop.ProjectObjectives }

func wailsBindings(handlers desktopHandlers) []any {
	return []any{
		&AgentConnection{handlers.Connection},
		&KnowledgeSource{handlers.Knowledge},
		&HarnessConsole{handlers.Console},
		&IssueRuntime{handlers.Issues},
		&DeliveryRuntime{handlers.Deliveries},
		&ExecutionTracer{handlers.Tracer},
		&ProjectDocuments{handlers.Documents},
		&ProjectObjectives{handlers.Objectives},
	}
}
