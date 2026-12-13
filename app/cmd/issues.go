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
	"github.com/anvh2/agentic-engineering/app/internal/service/delivery"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/service/project"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/work"
)

type issueRuntime struct {
	service       *workflow.Service
	projects      *project.Service
	board         *work.Service
	deliveries    *delivery.Service
	agents        *team.Registry
	settings      *configuration.Service
	library       *knowledge.Library
	conversations *collaboration.Conversations
	previews      *runtime.Previews
	launcher      *runtime.Launcher
	collaboration *collaborationRuntime
	stopEvents    func()
}

func startIssues(ctx context.Context, cfg config.Config, log logr.Logger, native *nativeTeam, notification ...func(string)) (*issueRuntime, error) {
	engine, err := startCollaboration(ctx, cfg, log)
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
	agents := team.NewRegistry(engine.store, log.WithName("team"))
	library := knowledge.NewLibrary(engine.store, log.WithName("knowledge"))
	settings := configuration.New(engine.store, log.WithName("configuration"))
	paths, err := settings.HarnessPaths(ctx, nil)
	if err != nil {
		stopEvents()
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(fmt.Errorf("load harness settings: %w", err), engine.close(cleanup))
	}
	native.configure(paths)
	evidenceDir := filepath.Join(cfg.DataDir, "evidence")
	deliveryConfig := delivery.Config{
		Store:    engine.store,
		Git:      workspace.Git{},
		Provider: deliveryProvider(),
		Registry: registry.GoModules{},
		PatchDir: evidenceDir,
		Notify:   notify,
		Log:      log,
	}
	delivering, err := delivery.New(ctx, deliveryConfig)
	if err != nil {
		stopEvents()
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(fmt.Errorf("create delivery service: %w", err), engine.close(cleanup))
	}
	builder := runtime.NewContextBuilder(engine.store, knowledge.BuildKnowledgeContext)
	serviceConfig := workflow.Config{
		Deliveries:   delivering,
		Turns:        engine.runner,
		ProbeTimeout: cfg.ProbeTimeout,
		Limits: workflow.TurnLimits{
			Duration:         cfg.TurnTimeout,
			Silence:          cfg.TurnSilence,
			RepeatedFailures: cfg.TurnRepeatedFailures,
			ToolCalls:        cfg.TurnToolCalls,
		},
		Runtime:         engine.turns,
		Mailbox:         engine.mailbox,
		Board:           engine.store,
		Durable:         engine.store,
		Events:          engine.events,
		Agents:          agents,
		RolePreferences: agents.RoleSkillPreferences,
		Context:         builder,
		Knowledge:       builder.LoadAgentKnowledge,
		Harness:         harnessResolver(native),
		EvidenceDir:     evidenceDir,
		Notify:          notify,
		Log:             log,
		Tracer:          engine.observability.tracer(),
		Settings:        engine.store.DesktopSettings,
	}
	service, err := workflow.New(ctx, serviceConfig)
	if err != nil {
		stopEvents()
		closeDeliveries(ctx, delivering, cfg.ShutdownTimeout, log)
		// Startup can fail after Wails has cancelled its context.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(fmt.Errorf("create issue service: %w", err), engine.close(cleanup))
	}
	engine.runner.OnMessage(service.ObjectiveChanged)
	delivering.Hold(service.Quarantined()...)
	// Recovery resumes deliveries an earlier run left open, after the issue
	// service has restored its executions.
	if err := delivering.Start(); err != nil {
		log.Error(err, "start delivery service")
	}
	if recorder := engine.observability.tracer(); recorder != nil {
		reconcileCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		if n, err := recorder.Reconcile(reconcileCtx, engine.observability.store, service.TraceResolver(reconcileCtx)); err != nil {
			log.Error(err, "reconcile execution traces")
		} else if n > 0 {
			log.Info("finalized execution traces left open by an earlier run", "count", n)
		}
		cancel()
	}
	return &issueRuntime{
		service:       service,
		projects:      project.New(engine.store, log),
		board:         work.New(engine.store, service, log),
		deliveries:    delivering,
		agents:        agents,
		settings:      settings,
		library:       library,
		collaboration: engine,
		conversations: collaboration.NewConversations(engine.store, log),
		previews:      runtime.NewPreviews(agents, engine.store, builder, log),
		launcher:      runtime.NewLauncher(engine.store.DesktopSettings, agents.RoleSkillPreferences),
		stopEvents:    stopEvents,
	}, nil
}

func (r *issueRuntime) close(ctx context.Context, timeout time.Duration, log logr.Logger) {
	// Workers must finish persisting terminal state after Wails has shut down.
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	closeErr := r.service.Close(shutdown)
	if closeErr != nil {
		log.Error(closeErr, "wait for issue shutdown")
		// The database must stay open while workers finish.
		closeErr = r.service.Close(context.WithoutCancel(shutdown))
	}
	if closeErr != nil {
		log.Error(closeErr, "join issue workers")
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
func closeDeliveries(ctx context.Context, service *delivery.Service, timeout time.Duration, log logr.Logger) {
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	if err := service.Close(shutdown); err != nil {
		log.Error(err, "wait for delivery shutdown")
	}
}
