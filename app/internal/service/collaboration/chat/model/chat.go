// Package chat holds the persisted Chat page records.
package chat

import "encoding/json"

// Role says who wrote a message.
type Role string

const (
	Director Role = "DIRECTOR"
	Agent    Role = "AGENT"
	// System marks replies produced by the application, such as /help.
	System Role = "SYSTEM"
)

// Key identifies one conversation: a Team agent's or a harness console's,
// within one project or outside any.
type Key struct {
	AgentID   string `json:"agentId"`
	Harness   string `json:"harness"`
	ProjectID string `json:"projectId"`
}

// Valid reports whether the key names exactly one participant.
func (k Key) Valid() bool {
	console := k.Harness == "Claude" || k.Harness == "Codex"
	return (k.AgentID != "" && k.Harness == "") || (k.AgentID == "" && console)
}

// Block is one rendered part of a reply: text, or a tool call and its state.
type Block struct {
	Kind   string `json:"kind"`
	Text   string `json:"text,omitempty"`
	ID     string `json:"id,omitempty"`
	Label  string `json:"label,omitempty"`
	Status string `json:"status,omitempty"`
	Output string `json:"output,omitempty"`
}

// Message is one entry of a conversation.
type Message struct {
	Role   Role    `json:"role"`
	Author string  `json:"author"`
	Body   string  `json:"body"`
	Blocks []Block `json:"blocks"`
	// Error is why a reply did not finish; empty for a completed message.
	Error string `json:"error"`
	At    string `json:"at"`
	// Usage is what the harness reported for this reply, stored beside it. It is
	// never sent to the frontend with the message.
	Usage *Usage `json:"-"`
}

// SourceACP is where a reply's usage figures come from: the ACP prompt response
// and session usage updates.
const SourceACP = "ACP"

// Usage is what the harness reported for one reply. A nil figure was not
// reported; it is never stored as zero.
type Usage struct {
	// Provider is the harness that answered, Claude or Codex.
	Provider string
	// Source is SourceACP.
	Source                               string
	Input, CacheRead, CacheWrite, Output *int64
	// SessionCost is the harness's cumulative session cost in USD, nil when not
	// reported. A reply's own cost is derived from it by the store.
	SessionCost *float64
	// SessionReused says the cumulative cost continues the previous reply's
	// live session; otherwise the counter started with this reply.
	SessionReused bool
}

// ProviderUsage totals the stored usage of one harness's Chat replies.
type ProviderUsage struct {
	Provider string `json:"provider"`
	// Replies is how many replies have a usage record.
	Replies    int   `json:"replies"`
	Input      int64 `json:"inputTokens"`
	CacheRead  int64 `json:"cacheReadTokens"`
	CacheWrite int64 `json:"cacheWriteTokens"`
	Output     int64 `json:"outputTokens"`
	// CostReplies is how many of those replies have a cost; the others report
	// none, which is not a cost of zero.
	CostReplies int     `json:"costReplies"`
	CostUSD     float64 `json:"costUsd"`
}

// UsageSummary totals Director Chat usage, apart from issue spend.
type UsageSummary struct {
	Providers []ProviderUsage `json:"providers"`
	// Unrecorded counts agent replies with no usage record: sent before usage
	// was kept, failed before a report, or reported none.
	Unrecorded int `json:"unrecorded"`
}

// Conversation is a stored conversation with its latest messages.
type Conversation struct {
	Key
	// RepositoryDir overrides the project's default repository; empty keeps it.
	RepositoryDir string `json:"repositoryDir"`
	// LastSession is what the harness last reported about its session.
	LastSession json.RawMessage `json:"lastSession"`
	Messages    []Message       `json:"messages"`
}
