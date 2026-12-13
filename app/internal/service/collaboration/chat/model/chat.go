package chat

type Role string

const (
	Director Role = "DIRECTOR"
	Agent    Role = "AGENT"
	System   Role = "SYSTEM"
)

type Block struct {
	Kind   string `json:"kind"`
	Text   string `json:"text,omitempty"`
	ID     string `json:"id,omitempty"`
	Label  string `json:"label,omitempty"`
	Status string `json:"status,omitempty"`
	Output string `json:"output,omitempty"`
}
