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
