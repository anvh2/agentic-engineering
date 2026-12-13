package chat

import (
	"encoding/json"

	chatmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
)

type Key struct {
	AgentID   string `json:"agentId"`
	Harness   string `json:"harness"`
	ProjectID string `json:"projectId"`
}

func (k Key) Valid() bool {
	console := k.Harness == "CLAUDE" || k.Harness == "CODEX"
	return (k.AgentID != "" && k.Harness == "") || (k.AgentID == "" && console)
}

type Message struct {
	Role   chatmodel.Role    `json:"role"`
	Author string            `json:"author"`
	Body   string            `json:"body"`
	Blocks []chatmodel.Block `json:"blocks"`
	Error  string            `json:"error"`
	At     string            `json:"at"`
	Usage  *Usage            `json:"-"`
}

type Usage struct {
	Provider                             string
	Input, CacheRead, CacheWrite, Output *int64
	SessionCost                          *float64
	SessionReused                        bool
}

type ProviderUsage struct {
	Provider    string  `json:"provider"`
	Replies     int     `json:"replies"`
	Input       int64   `json:"inputTokens"`
	CacheRead   int64   `json:"cacheReadTokens"`
	CacheWrite  int64   `json:"cacheWriteTokens"`
	Output      int64   `json:"outputTokens"`
	CostReplies int     `json:"costReplies"`
	CostUSD     float64 `json:"costUsd"`
}

type UsageSummary struct {
	Providers  []ProviderUsage `json:"providers"`
	Unrecorded int             `json:"unrecorded"`
}

type Conversation struct {
	Key
	RepositoryDir string          `json:"repositoryDir"`
	LastSession   json.RawMessage `json:"lastSession"`
	Messages      []Message       `json:"messages"`
}
