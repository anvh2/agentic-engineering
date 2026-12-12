package cmd

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/external/registry"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/handler/desktop"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/configuration"
	deliveries "github.com/anvh2/agentic-engineering/app/internal/service/delivery"
	issues "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/service/project"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/work"
)

type issueRuntime struct {
	service       *issues.Service
	projects      *project.Service
	board         *work.Service
	deliveries    *deliveries.Service
	agents        *team.Registry
	settings      *configuration.Service
	library       *knowledge.Library
	conversations *collaboration.Conversations
	collaboration *collaborationRuntime
	stopEvents    func()
}

func startIssues(ctx context.Context, cfg config.Config, log logr.Logger, native *nativeTeam, notification ...func(string)) (*issueRuntime, error) {
	runtime, err := startCollaboration(ctx, cfg, log)
	if err != nil {
		return nil, err
	}
	var notify func(string)
	stopEvents := func() {}
	if len(notification) == 0 {
		events, stop := desktop.StartIssueEvents(ctx)
		notify, stopEvents = events.Notify, stop
	} else {
		notify = notification[0]
	}
	agents := team.NewRegistry(runtime.store, log.WithName("team"))
	library := knowledge.NewLibrary(runtime.store, log.WithName("knowledge"))
	settings := configuration.New(runtime.store, log.WithName("configuration"))
	paths, err := settings.HarnessPaths(ctx, nil)
	if err != nil {
		stopEvents()
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(fmt.Errorf("load harness settings: %w", err), runtime.close(cleanup))
	}
	native.configure(paths)
	evidenceDir := filepath.Join(cfg.DataDir, "evidence")
	delivering, err := deliveries.New(ctx, deliveries.Config{
		Store:    runtime.store,
		Git:      workspace.Git{},
		Provider: deliveryProvider(),
		Registry: registry.GoModules{},
		PatchDir: evidenceDir,
		Notify:   notify,
		Log:      log,
	})
	if err != nil {
		stopEvents()
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(fmt.Errorf("create delivery service: %w", err), runtime.close(cleanup))
	}
	serviceConfig := issues.Config{
		Deliveries:   delivering,
		Turns:        runtime.runner,
		ProbeTimeout: cfg.ProbeTimeout,
		Limits: issues.TurnLimits{
			Duration:         cfg.TurnTimeout,
			Silence:          cfg.TurnSilence,
			RepeatedFailures: cfg.TurnRepeatedFailures,
			ToolCalls:        cfg.TurnToolCalls,
		},
		Store:           runtime.service,
		Board:           runtime.store,
		Durable:         runtime.store,
		Events:          runtime.events,
		Agents:          agents,
		RolePreferences: agents.RoleSkillPreferences,
		Context:         issues.NewContextBuilder(runtime.store),
		Knowledge:       issues.LoadAgentKnowledge,
		Harness:         harnessResolver(native),
		EvidenceDir:     evidenceDir,
		Notify:          notify,
		Log:             log,
		Tracer:          runtime.observability.tracer(),
		Settings:        runtime.store.DesktopSettings,
	}
	service, err := issues.New(ctx, serviceConfig)
	if err != nil {
		stopEvents()
		closeDeliveries(ctx, delivering, cfg.ShutdownTimeout, log)
		// Startup can fail after Wails has cancelled its context.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(fmt.Errorf("create issue service: %w", err), runtime.close(cleanup))
	}
	runtime.runner.OnMessage(service.ObjectiveChanged)
	delivering.Hold(service.Quarantined()...)
	// Recovery resumes deliveries an earlier run left open, after the issue
	// service has restored its executions.
	if err := delivering.Start(); err != nil {
		log.Error(err, "start delivery service")
	}
	if recorder := runtime.observability.tracer(); recorder != nil {
		reconcileCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		if n, err := recorder.Reconcile(reconcileCtx, runtime.observability.store, service.TraceResolver(reconcileCtx)); err != nil {
			log.Error(err, "reconcile execution traces")
		} else if n > 0 {
			log.Info("finalized execution traces left open by an earlier run", "count", n)
		}
		cancel()
	}
	return &issueRuntime{service: service, projects: project.New(runtime.store, log), board: work.New(runtime.store, service, log), deliveries: delivering, agents: agents, settings: settings, library: library, collaboration: runtime, conversations: collaboration.NewConversations(runtime.store, log), stopEvents: stopEvents}, nil
}

func (r *issueRuntime) close(ctx context.Context, timeout time.Duration, log logr.Logger) {
	// Workers must finish persisting terminal state after Wails has shut down.
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	if err := r.service.Close(shutdown); err != nil {
		log.Error(err, "wait for issue shutdown")
		// The database must stay open while workers finish.
		if err := r.service.Close(context.WithoutCancel(shutdown)); err != nil {
			log.Error(err, "join issue workers")
		}
	}
	closeDeliveries(ctx, r.deliveries, timeout, log)
	r.stopEvents()
	// Give the transport a full cleanup budget after draining issue workers.
	transportCtx, stopTransport := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer stopTransport()
	if err := r.collaboration.close(transportCtx); err != nil {
		log.Error(err, "close collaboration runtime")
	}
}

// closeDeliveries stops delivery drivers and joins them. Delivery records are
// durable, so an interrupted operation is reconciled at the next start.
func closeDeliveries(ctx context.Context, service *deliveries.Service, timeout time.Duration, log logr.Logger) {
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	if err := service.Close(shutdown); err != nil {
		log.Error(err, "wait for delivery shutdown")
	}
}
