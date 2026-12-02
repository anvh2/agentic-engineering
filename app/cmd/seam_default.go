//go:build !agentmock

package cmd

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
)

// nativeAdapters are the production native adapters.
func nativeAdapters() []collaboration.Adapter {
	return []collaboration.Adapter{agent.ClaudeAdapter{}, agent.CodexAdapter{}}
}

// harnessResolver finds the real harness executables and verifies their login.
func harnessResolver(native *nativeTeam) func(context.Context, string, string) (agent.Binary, string, error) {
	return native.resolve
}
