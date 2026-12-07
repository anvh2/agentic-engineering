package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/handler/mcp"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

type collaborationRuntime struct {
	runner        *collaboration.Runner
	service       *core.Service
	endpoint      *mcp.Endpoint
	store         *sqlite.Coordination
	lease         *os.File
	events        *store.EventWriter
	observability *observabilityRuntime
}

func startCollaboration(ctx context.Context, cfg config.Config, log logr.Logger) (_ *collaborationRuntime, err error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create app data directory: %w", err)
	}
	lease, err := agent.OpenLease(filepath.Join(cfg.DataDir, "runtime.lock"))
	if err != nil {
		return nil, fmt.Errorf("another instance or an earlier native turn owns the runtime: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, lease.Close())
		}
	}()
	database, err := sqlite.OpenCoordination(ctx, filepath.Join(cfg.DataDir, "collaboration.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		return nil, fmt.Errorf("open collaboration store: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, database.Close())
		}
	}()
	telemetry, telemetryErr := startObservability(ctx, cfg.DataDir, log)
	if telemetryErr != nil {
		log.Error(telemetryErr, "observability unavailable; executions continue without traces")
	}
	defer func() {
		if err != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
			defer cancel()
			err = errors.Join(err, telemetry.close(cleanup))
		}
	}()
	service := core.New(database, log)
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
	eventConfig := store.DefaultEventConfig()
	eventConfig.Size = cfg.EventBatchSize
	eventConfig.Capacity = cfg.EventCapacity
	eventConfig.Interval = cfg.EventFlushInterval
	events, err := store.StartEventWriter(ctx, eventConfig, database.WriteExecutionEvents)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			// Startup cleanup owns the event writer even after cancellation.
			err = errors.Join(err, events.Close(context.WithoutCancel(ctx)))
		}
	}()
	runnerConfig := collaboration.Config{
		Service:             service,
		Lease:               lease,
		NativeTurnLimit:     cfg.NativeTurnLimit,
		MCPURL:              endpoint.URL,
		EvidenceDir:         filepath.Join(cfg.DataDir, "evidence"),
		Adapters:            nativeAdapters(),
		PersistentClaude:    persistentClaude(service),
		PersistentCodex:     persistentCodex(service),
		Log:                 log,
		Telemetry:           telemetry.targets,
		OnTelemetryDegraded: telemetry.telemetryDegraded,
	}
	runner, err := collaboration.Start(ctx, runnerConfig)
	if err != nil {
		return nil, fmt.Errorf("start collaboration runner: %w", err)
	}
	service.SetMessageNotifier(runner.NotifyMessage)
	return &collaborationRuntime{runner: runner, service: service, endpoint: endpoint, store: database, lease: lease, events: events, observability: telemetry}, nil
}

func (r *collaborationRuntime) close(ctx context.Context) error {
	r.runner.Close()
	// No producer is active after runner.Close and the issue workers have
	// drained. The event writer must finish before closing SQLite.
	return errors.Join(r.endpoint.Close(ctx), r.events.Close(context.WithoutCancel(ctx)), r.store.Close(), r.observability.close(ctx), r.lease.Close())
}
