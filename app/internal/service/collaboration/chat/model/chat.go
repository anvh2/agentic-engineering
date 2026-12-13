// Package chat holds the persisted Chat page records.
package chat

// Role says who wrote a message.
type Role string

const (
	Director Role = "DIRECTOR"
	Agent    Role = "AGENT"
	// System marks replies produced by the application, such as /help.
	System Role = "SYSTEM"
)

// Block is one rendered part of a reply: text, or a tool call and its state.
type Block struct {
	Kind   string `json:"kind"`
	Text   string `json:"text,omitempty"`
	ID     string `json:"id,omitempty"`
	Label  string `json:"label,omitempty"`
	Status string `json:"status,omitempty"`
	Output string `json:"output,omitempty"`
}
