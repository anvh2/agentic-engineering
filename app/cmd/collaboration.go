package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/handler/mcp"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

type collaborationRuntime struct {
	runner        *execruntime.Runner
	turns         *execruntime.Service
	mailbox       *collaboration.Service
	endpoint      *mcp.Endpoint
	store         *sqlite.Store
	lease         *os.File
	watcher       io.Closer // nil when no watcher runs; closed last
	events        *store.EventWriter
	observability *observabilityRuntime
}

func startCollaboration(ctx context.Context, cfg config.Config, log logr.Logger) (_ *collaborationRuntime, err error) {
	if err := privateDirectory(cfg.DataDir); err != nil {
		return nil, err
	}
	// What an earlier run of the application left behind holds the runtime lock,
	// so it ends before the lock is taken.
	records, _ := processRecords(cfg.DataDir)
	if ended, err := agent.EndOrphans(records); err != nil {
		log.Error(err, "end processes of an earlier run", "ended", ended)
	} else if ended > 0 {
		log.Info("ended processes of an earlier run", "ended", ended)
	}
	var watcher io.Closer
	if err := agent.RecordProcesses(records, 5*time.Second); err != nil {
		log.Error(err, "record native processes; a crash may leave some running")
	} else if watcher, err = startProcessWatcher(cfg.DataDir); err != nil {
		log.Error(err, "watch native processes; after a crash they run until the next start")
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
	pool := sqlite.DefaultConfig()
	pool.MaxOpenConns, pool.MaxIdleConns, pool.MaxConnLifetime = cfg.SQLiteMaxOpenConns, cfg.SQLiteMaxIdleConns, cfg.SQLiteConnLifetime
	database, err := sqlite.OpenStore(ctx, filepath.Join(cfg.DataDir, "collaboration.sqlite"), pool)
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
	runtime := execruntime.New(database, log, execruntime.UsageLedger{Report: observability.RecordReport, Lost: observability.RecordLost})
	mailbox := collaboration.New(database, runtime, log)
	if _, err := runtime.RecoverInterrupted(ctx); err != nil {
		return nil, fmt.Errorf("recover collaboration store: %w", err)
	}
	endpoint, err := mcp.Start(ctx, runtime, mailbox, log)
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
	runnerConfig := execruntime.Config{
		Service:             runtime,
		Lease:               lease,
		NativeTurnLimit:     cfg.NativeTurnLimit,
		MCPURL:              endpoint.URL,
		EvidenceDir:         filepath.Join(cfg.DataDir, "evidence"),
		Adapters:            nativeAdapters(),
		Log:                 log,
		Telemetry:           telemetry.targets,
		OnTelemetryDegraded: telemetry.telemetryDegraded,
	}
	runner, err := execruntime.Start(ctx, runnerConfig)
	if err != nil {
		return nil, fmt.Errorf("start collaboration runner: %w", err)
	}
	mailbox.SetMessageNotifier(runner.NotifyMessage)
	return &collaborationRuntime{
		runner:        runner,
		turns:         runtime,
		mailbox:       mailbox,
		endpoint:      endpoint,
		store:         database,
		lease:         lease,
		watcher:       watcher,
		events:        events,
		observability: telemetry,
	}, nil
}

// privateDirectory creates the directory that holds the application's records,
// or closes an existing one to other users. The directory is what protects
// them: DuckDB creates its write-ahead log readable by everyone, and does so
// again after every checkpoint.
func privateDirectory(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return fmt.Errorf("create app data directory: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("inspect app data directory: %w", err)
	}
	if info.Mode().Perm()&0o077 == 0 {
		return nil
	}
	if err := os.Chmod(path, info.Mode().Perm()&0o700); err != nil {
		return fmt.Errorf("make app data directory private: %w", err)
	}
	return nil
}

func (r *collaborationRuntime) close(ctx context.Context) error {
	r.runner.Close()
	// No producer is active after runner.Close and the issue workers have
	// drained. The event writer must finish before closing SQLite.
	err := errors.Join(r.endpoint.Close(ctx), r.events.Close(context.WithoutCancel(ctx)), r.store.Close(), r.observability.close(ctx), r.lease.Close())
	if r.watcher != nil {
		err = errors.Join(err, r.watcher.Close())
	}
	return err
}
