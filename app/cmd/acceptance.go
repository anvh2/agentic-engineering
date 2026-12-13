//go:build nativeacceptance

package cmd

import (
	"context"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/service/project"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/work"
)

func StartAcceptanceRuntime(ctx context.Context, cfg config.Config, log logr.Logger) (service *workflow.Service, board Board, agents *team.Registry, stop func(), err error) {
	runtime, err := startIssues(ctx, cfg, log, &nativeTeam{}, func(string) {})
	if err != nil {
		return nil, Board{}, nil, nil, err
	}
	stop = func() { runtime.close(ctx, cfg.ShutdownTimeout, log) }
	return runtime.service, Board{Projects: runtime.projects, Issues: runtime.board}, runtime.agents, stop, nil
}

type Board struct {
	Projects *project.Service
	Issues   *work.Service
}
