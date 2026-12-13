package chat

import (
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"
)

type runResult struct {
	chatapi.Result
	scope   string
	harness string
}

type sessionReport struct {
	SessionID  string                  `json:"sessionId"`
	Scope      string                  `json:"scope,omitempty"`
	Commands   []acpclient.Command     `json:"commands"`
	ACPUsage   *acpclient.Usage        `json:"acpUsage,omitempty"`
	ACPContext *acpclient.ContextUsage `json:"acpContext,omitempty"`
}
