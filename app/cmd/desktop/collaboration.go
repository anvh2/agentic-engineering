package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/handler/mcp"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

type collaborationRuntime struct {
	runner   *collaboration.Runner
	service  *core.Service
	endpoint *mcp.Endpoint
	store    *sqlite.Coordination
}

func startCollaboration(ctx context.Context, cfg config.Config, log logr.Logger) (_ *collaborationRuntime, err error) {
	store, err := sqlite.OpenCoordination(ctx, filepath.Join(cfg.DataDir, "collaboration.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		return nil, fmt.Errorf("open collaboration store: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, store.Close())
		}
	}()
	service := core.New(store, log)
	if _, err := service.RecoverInterrupted(ctx); err != nil {
		return nil, fmt.Errorf("recover collaboration store: %w", err)
	}
	endpoint, err := mcp.Start(ctx, service, log)
	if err != nil {
		return nil, fmt.Errorf("start embedded MCP: %w", err)
	}
	defer func() {
		if err != nil {
			// Resource cleanup must finish even if startup was cancelled.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
			defer cancel()
			err = errors.Join(err, endpoint.Close(cleanup))
		}
	}()
	runnerConfig := collaboration.Config{
		Service:     service,
		MCPURL:      endpoint.URL,
		EvidenceDir: filepath.Join(cfg.DataDir, "evidence"),
		Adapters:    []collaboration.Adapter{agent.ClaudeAdapter{}, agent.CodexAdapter{}},
		Log:         log,
	}
	runner, err := collaboration.Start(ctx, runnerConfig)
	if err != nil {
		return nil, fmt.Errorf("start collaboration runner: %w", err)
	}
	service.SetMessageNotifier(runner.NotifyMessage)
	return &collaborationRuntime{runner: runner, service: service, endpoint: endpoint, store: store}, nil
}

func (r *collaborationRuntime) close(ctx context.Context) error {
	r.runner.Close()
	return errors.Join(r.endpoint.Close(ctx), r.store.Close())
}
