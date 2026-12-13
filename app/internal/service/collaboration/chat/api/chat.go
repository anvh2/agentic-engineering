package chat

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
)

type Result struct {
	Output                 string                             `json:"output"`
	Error                  string                             `json:"error"`
	RunID                  string                             `json:"runId,omitempty"`
	EstimatedContextTokens int64                              `json:"estimatedContextTokens,omitempty"`
	KnowledgeEvents        []knowledgeapi.KnowledgeTraceEvent `json:"knowledgeEvents,omitempty"`
	SessionID              string                             `json:"sessionId,omitempty"`
	SessionReused          bool                               `json:"sessionReused,omitempty"`
	SessionResumed         bool                               `json:"sessionResumed,omitempty"`
	Commands               []acpclient.Command                `json:"commands"`
	ACPUsage               *acpclient.Usage                   `json:"acpUsage,omitempty"`
	ACPContext             *acpclient.ContextUsage            `json:"acpContext,omitempty"`
}

type Events struct {
	Chat      func(name, kind, body string)
	Knowledge func(knowledgeapi.KnowledgeTraceEvent)
}

type RolePreferences func(ctx context.Context, role, harness string) ([]string, error)

type Prompt struct {
	Harness    string
	BinaryPath string
	Directory  string
	Text       string
}

type AgentPrompt struct {
	Harness    string
	BinaryPath string
	Model      string
	ProjectID  string
	Author     string
	Knowledge  knowledgeapi.KnowledgeContextRequest
	Text       string
}
