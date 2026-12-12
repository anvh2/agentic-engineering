//go:build !agentmock

package cmd

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	deliveries "github.com/anvh2/agentic-engineering/app/internal/service/delivery"
	collaboration "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
)

// nativeAdapters are the production native adapters.
func nativeAdapters() []collaboration.Adapter {
	return []collaboration.Adapter{agent.ClaudeAdapter{}, agent.CodexAdapter{}}
}

// chatRuntime is direct Chat over the production ACP pool.
func chatRuntime(cfg chat.Config, pool *acpclient.Pool) (chat.Config, chat.ACP) { return cfg, pool }

// harnessResolver finds the real harness executables and verifies their login.
func harnessResolver(native *nativeTeam) func(context.Context, string, string) (agent.Binary, string, error) {
	return native.resolve
}

// deliveryProvider drives the Director's own GitHub login through the gh CLI.
func deliveryProvider() deliveries.Provider { return remote.NewGitHub(0) }
