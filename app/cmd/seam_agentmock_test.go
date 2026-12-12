//go:build agentmock

package cmd

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
)

func TestMockChatRuntimeNeverUsesTheProductionPool(t *testing.T) {
	previous := mockChat
	t.Cleanup(func() { mockChat = previous })
	mockChat = nil
	pool := acpclient.New(time.Minute, logr.Discard())
	_, transport := chatRuntime(chat.Config{}, pool)
	if transport == chat.ACP(pool) {
		t.Fatal("mock chat used the production ACP pool")
	}
	if _, err := transport.Run(context.Background(), acpclient.Prompt{}, nil, nil); !errors.Is(err, agent.ErrMockBuild) {
		t.Fatalf("chat without a stand-in = %v, want a refusal", err)
	}
}
