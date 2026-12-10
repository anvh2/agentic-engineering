//go:build agentmock

package cmd

import (
	"context"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/service/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/deliveries"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
)

// This file exists only in builds made with -tags agentmock, for acceptance
// runs of the desktop application. It replaces the native agent processes and
// nothing else: SQLite, MCP, worktrees, the runner and the UI stay real.

var mockAdapters []collaboration.Adapter

// UseMockAgents installs the adapters that stand in for the native CLIs.
func UseMockAgents(adapters ...collaboration.Adapter) { mockAdapters = adapters }

func nativeAdapters() []collaboration.Adapter { return mockAdapters }

var mockChat chat.ACP

// UseMockChat installs the transport that stands in for the ACP adapters.
func UseMockChat(transport chat.ACP) { mockChat = transport }

// chatRuntime never returns the production pool: without an installed stand-in,
// direct Chat fails. The legacy CLI route is switched off for the same reason.
func chatRuntime(cfg chat.Config, _ *acpclient.Pool) (chat.Config, chat.ACP) {
	cfg.Legacy = false
	if mockChat != nil {
		return cfg, mockChat
	}
	return cfg, refusedChat{}
}

type refusedChat struct{}

func (refusedChat) Run(context.Context, acpclient.Prompt, func(acpclient.Update), func(acpclient.Start)) (acpclient.Result, error) {
	return acpclient.Result{}, agent.ErrMockBuild
}

func (refusedChat) Close() error { return nil }

// persistentClaude and persistentCodex are absent in mock builds: the mock
// adapters stand in for the whole native transport, so there is no process to
// keep alive.
func persistentClaude(*core.Service) collaboration.Adapter { return nil }

func persistentCodex(*core.Service) collaboration.Adapter { return nil }

func harnessResolver(*nativeTeam) func(context.Context, string, string) (agent.Binary, string, error) {
	return func(_ context.Context, harness, model string) (agent.Binary, string, error) {
		kind := agent.Claude
		if harness == team.HarnessCodex {
			kind = agent.Codex
		}
		if model == "Default" {
			model = ""
		}
		return agent.Binary{Kind: kind, Path: "/mock/" + string(kind), Version: "agentmock"}, model, nil
	}
}

// refusedProvider keeps acceptance runs away from any real hosting provider.
type refusedProvider struct{}

var errMockProvider = errors.New("the hosting provider is not available in agentmock builds")

func (refusedProvider) FindPullRequest(context.Context, remote.Repository, string) (remote.PullRequest, bool, error) {
	return remote.PullRequest{}, false, errMockProvider
}

func (refusedProvider) CreateDraft(context.Context, remote.CreateRequest) (remote.PullRequest, error) {
	return remote.PullRequest{}, errMockProvider
}

func (refusedProvider) Status(context.Context, remote.Repository, int) (remote.Status, error) {
	return remote.Status{}, errMockProvider
}

func (refusedProvider) MarkReady(context.Context, remote.Repository, int) error {
	return errMockProvider
}

func (refusedProvider) Merge(context.Context, remote.Repository, int, string) (remote.PullRequest, error) {
	return remote.PullRequest{}, errMockProvider
}

func deliveryProvider() deliveries.Provider { return refusedProvider{} }
