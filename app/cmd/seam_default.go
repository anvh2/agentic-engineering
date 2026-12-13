//go:build !agentmock

package cmd

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/delivery"
	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
)

func nativeAdapters() []execruntime.Adapter {
	return []execruntime.Adapter{agent.ClaudeAdapter{}, agent.CodexAdapter{}}
}

func chatRuntime(cfg chat.Config, pool *acpclient.Pool) (chat.Config, chat.ACP) { return cfg, pool }

func harnessResolver(native *nativeTeam) func(context.Context, string, string) (agent.Binary, string, error) {
	return native.resolve
}

func deliveryProvider() delivery.Provider { return remote.NewGitHub(0) }
