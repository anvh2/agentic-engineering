//go:build agentmock

package cmd

import (
	"context"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/delivery"
	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
)

var mockAdapters []execruntime.Adapter

func UseMockAgents(adapters ...execruntime.Adapter) { mockAdapters = adapters }

func nativeAdapters() []execruntime.Adapter { return mockAdapters }

var mockChat chat.ACP

func UseMockChat(transport chat.ACP) { mockChat = transport }

func chatRuntime(cfg chat.Config, _ *acpclient.Pool) (chat.Config, chat.ACP) {
	if mockChat != nil {
		return cfg, mockChat
	}
	return cfg, refusedChat{}
}

type refusedChat struct{}

func (refusedChat) Run(context.Context, acpclient.Prompt, func(acpclient.Update), func(acpclient.Start)) (acpclient.Result, error) {
	return acpclient.Result{}, agent.ErrMockBuild
}

func (refusedChat) RespondPermission(string, string, string) error {
	return acpclient.ErrApprovalNotPending
}

func (refusedChat) RespondDecision(string, string, acpclient.DecisionAnswer) error {
	return acpclient.ErrApprovalNotPending
}

func (refusedChat) Close() error { return nil }

func harnessResolver(*nativeTeam) workflow.HarnessResolver {
	return func(_ context.Context, harness models.Harness, model string) (agent.Binary, string, error) {
		kind := agent.Claude
		if harness == models.HarnessCodex {
			kind = agent.Codex
		}
		if model == "Default" {
			model = ""
		}
		return agent.Binary{Kind: kind, Path: "/mock/" + string(kind), Version: "agentmock"}, model, nil
	}
}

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

func deliveryProvider() delivery.Provider { return refusedProvider{} }

type refusedCI struct{}

func (refusedCI) Remote(context.Context, string) (remote.Repository, error) {
	return remote.Repository{}, errMockProvider
}

func (refusedCI) Checks(context.Context, remote.Repository, int) (remote.PullRequestChecks, error) {
	return remote.PullRequestChecks{}, errMockProvider
}

func ciReader() cli.CI { return refusedCI{} }
