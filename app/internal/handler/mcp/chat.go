package mcp

import (
	"context"

	"github.com/go-logr/logr"
	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	memoryapi "github.com/anvh2/agentic-engineering/app/api/memory"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// conversationClaim names the conversation of a chat session's credential.
const conversationClaim = "conversation"

// newChatServer serves direct conversations. It has the two read-only context
// tools and nothing of an execution, so a chat cannot send, review or read
// for an issue.
func newChatServer(chats Chats, log logr.Logger) *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{Name: "agentic-engineering", Version: "0.1.0"}, nil)
	registerContextTools(server, log, func(_ context.Context, req *sdk.CallToolRequest) (memoryapi.Access, error) {
		if req.Extra == nil {
			return nil, erp.Unauthenticated
		}
		id, ok := conversationOf(req.Extra.TokenInfo)
		if !ok {
			return nil, erp.Unauthenticated
		}
		turn := chats.Turn(id)
		if turn == nil {
			return nil, erp.Unauthenticated
		}
		return turn, nil
	})
	return server
}

func conversationOf(token *auth.TokenInfo) (int64, bool) {
	if token == nil {
		return 0, false
	}
	id, ok := token.Extra[conversationClaim].(int64)
	return id, ok
}
