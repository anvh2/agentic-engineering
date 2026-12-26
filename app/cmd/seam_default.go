//go:build !agentmock

package cmd

import (
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/delivery"
	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
)

func nativeAdapters() []execruntime.Adapter {
	return []execruntime.Adapter{agent.ClaudeAdapter{}, agent.CodexAdapter{}}
}

func chatRuntime(cfg chat.Config, pool *acpclient.Pool) (chat.Config, chat.ACP) { return cfg, pool }

func harnessResolver(native *nativeTeam) workflow.HarnessResolver {
	return native.resolve
}

func deliveryProvider() delivery.Provider { return remote.NewGitHub(0) }

func ciReader() cli.CI { return githubCI{github: remote.NewGitHub(0)} }
