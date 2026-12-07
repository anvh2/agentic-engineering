//go:build !agentmock

package cmd

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/service/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/deliveries"
)

// nativeAdapters are the production native adapters.
func nativeAdapters() []collaboration.Adapter {
	return []collaboration.Adapter{agent.ClaudeAdapter{}, agent.CodexAdapter{}}
}

// chatRuntime is direct Chat over the production ACP pool.
func chatRuntime(cfg chat.Config, pool *acpclient.Pool) (chat.Config, chat.ACP) { return cfg, pool }

// persistentClaude is the opt-in transport that keeps a Claude process alive
// between turns. It is created for every production run but used only for turns
// whose Director setting asks for it; each session's credential is minted and
// revoked by the core.
func persistentClaude(service *core.Service) collaboration.Adapter {
	return &agent.PersistentClaude{Credential: service.SessionCredential, Release: service.ReleaseSessionCredential}
}

func persistentCodex(service *core.Service) collaboration.Adapter {
	return &agent.PersistentCodex{Credential: service.SessionCredential, Release: service.ReleaseSessionCredential}
}

// harnessResolver finds the real harness executables and verifies their login.
func harnessResolver(native *nativeTeam) func(context.Context, string, string) (agent.Binary, string, error) {
	return native.resolve
}

// deliveryProvider drives the Director's own GitHub login through the gh CLI.
func deliveryProvider() deliveries.Provider { return remote.NewGitHub(0) }
