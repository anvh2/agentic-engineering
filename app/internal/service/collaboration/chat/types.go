package chat

import (
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"
)

// runResult is a result with what the service needs to store it.
type runResult struct {
	chatapi.Result
	// scope identifies the configuration a native session was created for.
	scope string
	// harness is the harness that answered, Claude or Codex.
	harness string
}

// sessionReport is the part of a result kept for the conversation.
type sessionReport struct {
	SessionID string `json:"sessionId"`
	// Scope guards a resume: the harness, directory, knowledge and role must
	// still be the ones the session was created for.
	Scope      string                  `json:"scope,omitempty"`
	Commands   []acpclient.Command     `json:"commands"`
	ACPUsage   *acpclient.Usage        `json:"acpUsage,omitempty"`
	ACPContext *acpclient.ContextUsage `json:"acpContext,omitempty"`
}
