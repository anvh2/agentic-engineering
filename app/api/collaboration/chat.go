package collaboration

import (
	"time"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// ChatKey identifies a conversation. A direct agent conversation is one of
// several for the same agent and project: ConversationID names it, and zero
// means the agent's latest active conversation.
type ChatKey struct {
	AgentID        int64          `json:"agent_id"`
	Harness        models.Harness `json:"harness"`
	ProjectID      int64          `json:"project_id"`
	ConversationID int64          `json:"conversation_id,omitempty"`
}

// DecisionAnswer is the Owner's reply to a form the agent asked: accept with
// the values filled in, or decline.
type DecisionAnswer = acpclient.DecisionAnswer

// Confirmation is how a card that asks the Owner for approval ended.
type Confirmation = acpclient.DecisionResolution

// The ends of a confirmation that callers tell apart. Answered is approved or
// rejected; see Confirmation.Approved.
const (
	ConfirmationAnswered = acpclient.ApprovalSelected
	ConfirmationTimedOut = acpclient.ApprovalTimedOut
)

func (k ChatKey) Valid() bool {
	console := k.Harness == models.HarnessClaude || k.Harness == models.HarnessCodex
	return k.ProjectID >= 0 && k.ConversationID >= 0 && ((k.AgentID > 0 && k.Harness == "") || (k.AgentID == 0 && console && k.ConversationID == 0))
}

type ChatConversation struct {
	ChatKey
	Title         string                `json:"title,omitempty"`
	Archived      bool                  `json:"archived,omitempty"`
	RepositoryDir string                `json:"repository_dir"`
	LatestSession *models.LatestSession `json:"latest_session,omitempty"`
	Messages      []models.Message      `json:"messages"`
}

// ConversationSummary is one direct conversation in the agent's list.
type ConversationSummary struct {
	ID        int64     `json:"id"`
	AgentID   int64     `json:"agent_id"`
	ProjectID int64     `json:"project_id"`
	Title     string    `json:"title"`
	Archived  bool      `json:"archived"`
	Messages  int64     `json:"messages"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ConversationRow is the stored form of a direct conversation with what the
// list needs: its message count and the first thing the Owner said.
type ConversationRow struct {
	models.Conversation
	Messages    int64
	FirstPrompt string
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
	// PeakContextTokens is the largest context the agent reported during the
	// turn; zero when it reported none.
	PeakContextTokens int64 `json:"peak_context_tokens,omitempty"`
	// ACPCostCurrent tells whether ACPContext's cumulative cost was reported
	// during this turn (see acpclient.Result.CostCurrent).
	ACPCostCurrent bool `json:"-"`
	// ProviderLimited says the turn ended on the provider's usage or rate
	// limit, as the runtime classifies native errors (agent.ProviderLimited).
	ProviderLimited bool `json:"provider_limited,omitempty"`
}

type ChatEvents struct {
	Chat func(name, kind, body string)
	// Turn is Chat with the conversation the event belongs to, so the Owner
	// can follow several conversations at once.
	Turn      func(key ChatKey, name, kind, body string)
	Knowledge func(knowledgeapi.KnowledgeTraceEvent)
}

type ChatPrompt struct {
	Harness    models.Harness
	BinaryPath string
	Directory  string
	Text       string
}

// ChatAttachment is a file the Owner adds to a message: its name, declared
// type and base64 content.
type ChatAttachment struct {
	Name     string `json:"name"`
	MimeType string `json:"mime_type"`
	Data     string `json:"data"`
}

type ChatAgentPrompt struct {
	Harness    models.Harness
	BinaryPath string
	Model      string
	AgentID    int64
	ProjectID  int64
	// ConversationID names the direct conversation the prompt belongs to; zero
	// means the agent's latest active conversation, created when there is none.
	ConversationID int64
	Author         string
	Knowledge      knowledgeapi.KnowledgeContextRequest
	Text           string
	Attachments    []ChatAttachment
	// FollowUp names the plan-event notes this prompt carries (ADR-024).
	FollowUp *models.MessageFollowUp
}
