package collaboration

import (
	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type ChatKey struct {
	AgentID   int64          `json:"agent_id"`
	Harness   models.Harness `json:"harness"`
	ProjectID int64          `json:"project_id"`
}

// DecisionAnswer is the Owner's reply to a form the agent asked: accept with
// the values filled in, or decline.
type DecisionAnswer = acpclient.DecisionAnswer

func (k ChatKey) Valid() bool {
	console := k.Harness == models.HarnessClaude || k.Harness == models.HarnessCodex
	return k.ProjectID >= 0 && ((k.AgentID > 0 && k.Harness == "") || (k.AgentID == 0 && console))
}

type ChatConversation struct {
	ChatKey
	RepositoryDir string                `json:"repository_dir"`
	LatestSession *models.LatestSession `json:"latest_session,omitempty"`
	Messages      []models.Message      `json:"messages"`
}

type ChatUsageSummary struct {
	Providers  []ChatUsageRow `json:"providers"`
	Unrecorded int64          `json:"unrecorded"`
}

type ChatResult struct {
	Output                 string                             `json:"output"`
	Error                  string                             `json:"error"`
	RunID                  string                             `json:"run_id,omitempty"`
	EstimatedContextTokens int64                              `json:"estimated_context_tokens,omitempty"`
	KnowledgeEvents        []knowledgeapi.KnowledgeTraceEvent `json:"knowledge_events,omitempty"`
	SessionID              string                             `json:"session_id,omitempty"`
	SessionReused          bool                               `json:"session_reused,omitempty"`
	SessionResumed         bool                               `json:"session_resumed,omitempty"`
	Commands               []acpclient.Command                `json:"commands"`
	ACPUsage               *acpclient.Usage                   `json:"acp_usage,omitempty"`
	ACPContext             *acpclient.ContextUsage            `json:"acp_context,omitempty"`
}

type ChatEvents struct {
	Chat      func(name, kind, body string)
	Knowledge func(knowledgeapi.KnowledgeTraceEvent)
}

type ChatPrompt struct {
	Harness    models.Harness
	BinaryPath string
	Directory  string
	Text       string
}

type ChatAgentPrompt struct {
	Harness    models.Harness
	BinaryPath string
	Model      string
	AgentID    int64
	ProjectID  int64
	Author     string
	Knowledge  knowledgeapi.KnowledgeContextRequest
	Text       string
}
