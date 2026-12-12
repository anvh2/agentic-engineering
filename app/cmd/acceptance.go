//go:build nativeacceptance

package cmd

import (
	"context"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/config"
	issues "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
)

// StartAcceptanceRuntime exposes the production wiring to tests/execution.
// The build tag keeps it out of the application binary. Call stop when done.
func StartAcceptanceRuntime(ctx context.Context, cfg config.Config, log logr.Logger) (service *issues.Service, agents *team.Registry, stop func(), err error) {
	runtime, err := startIssues(ctx, cfg, log, &nativeTeam{}, func(string) {})
	if err != nil {
		return nil, nil, nil, err
	}
	stop = func() { runtime.close(ctx, cfg.ShutdownTimeout, log) }
	return runtime.service, runtime.agents, stop, nil
}
