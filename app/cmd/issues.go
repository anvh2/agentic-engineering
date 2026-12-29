package cmd

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/handler/desktop"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/configuration"
	"github.com/anvh2/agentic-engineering/app/internal/service/delivery"
	"github.com/anvh2/agentic-engineering/app/internal/service/document"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/service/memory"
	"github.com/anvh2/agentic-engineering/app/internal/service/objective"
	"github.com/anvh2/agentic-engineering/app/internal/service/project"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/work"
)

type issueRuntime struct {
	service       workflow.Service
	projects      project.Service
	board         work.Service
	deliveries    delivery.Service
	agents        team.Service
	settings      configuration.Service
	library       knowledge.Library
	preferences   exemodels.RolePreferences
	previews      *runtime.Previews
	launcher      *runtime.Launcher
	collaboration *collaborationRuntime
	documents     document.Service
	memory        memory.Service
	objectives    *objective.Service
	notify        func(int64)
	stopEvents    func()
}

func startIssues(ctx context.Context, cfg config.Config, log logr.Logger, native *nativeTeam, notification ...func(int64)) (*issueRuntime, error) {
	engine, err := startCollaboration(ctx, cfg, log)
	if err != nil {
		return nil, err
	}
	var notify func(int64)
	stopEvents := func() {}
	if len(notification) == 0 {
		events, stop := desktop.StartIssueEvents(ctx)
		notify, stopEvents = events.Notify, stop
	} else {
		notify = notification[0]
	}
	// A second consumer of issue changes: the objective orchestration, created
	// once the workflow it starts executions with exists.
	var objectiveConsumer atomic.Pointer[func(int64)]
	notifyDesktop := notify
	notify = func(issueID int64) {
		notifyDesktop(issueID)
		if consume := objectiveConsumer.Load(); consume != nil {
			(*consume)(issueID)
		}
	}
	abort := func(cause error) (*issueRuntime, error) {
		stopEvents()
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(cause, engine.close(cleanup))
	}
	stored, err := engine.store.Settings(ctx)
	if err != nil {
		return abort(fmt.Errorf("load harness settings: %w", err))
	}
	native.configure(stored.Metadata.HarnessPaths)
	evidenceDir := filepath.Join(cfg.DataDir, "evidence")
	deliveryConfig := delivery.Config{
		Store:    engine.store,
		Git:      workspace.Git{},
		Provider: deliveryProvider(),
		PatchDir: evidenceDir,
		Notify:   notify,
		Log:      log,
	}
	delivering, err := delivery.New(ctx, deliveryConfig)
	if err != nil {
		return abort(fmt.Errorf("create delivery service: %w", err))
	}
	preferences := rolePreferences(engine.store.Roles)
	builder := runtime.NewContextBuilder(engine.store, knowledge.BuildKnowledgeContext)
	launcher := runtime.NewLauncher(engine.store.Settings, preferences)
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
		Runtime:     engine.turns,
		Mailbox:     engine.mailbox,
		Store:       engine.store,
		Events:      engine.events,
		Context:     builder,
		Launcher:    launcher,
		Harness:     harnessResolver(native),
		EvidenceDir: evidenceDir,
		Notify:      notify,
		Log:         log,
		Tracer:      engine.observability.tracer(),
		Memory:      engine.memory,
	}
	service, err := workflow.New(ctx, serviceConfig)
	if err != nil {
		closeDeliveries(ctx, delivering, cfg.ShutdownTimeout, log)
		return abort(fmt.Errorf("create issue service: %w", err))
	}
	engine.runner.OnMessage(service.ExecutionChanged)
	documentChanged, stopDocumentEvents := func(int64) {}, func() {}
	objectiveChanged, stopObjectiveEvents := func(int64) {}, func() {}
	if len(notification) == 0 {
		events, stop := desktop.StartDocumentEvents(ctx)
		documentChanged, stopDocumentEvents = events.Notify, stop
		events, stop = desktop.StartObjectiveEvents(ctx)
		objectiveChanged, stopObjectiveEvents = events.Notify, stop
	}
	documents := document.New(document.Config{
		Store:       engine.store,
		TemplateDir: filepath.Join(cfg.DataDir, "document-templates"),
		// git, with the workspace command timeout, verifies the commits of reports and evidence.
		CommitExists: workspace.CommitExists,
		Changed:      documentChanged,
		Log:          log,
	})
	objectives := objective.New(ctx, objective.Config{
		Store:      engine.store,
		Executions: service,
		Changed:    objectiveChanged,
		Log:        log,
	})
	consume := objectives.IssueChanged
	objectiveConsumer.Store(&consume)
	stopAll := stopEvents
	stopEvents = func() {
		stopObjectiveEvents()
		stopDocumentEvents()
		stopAll()
	}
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
		agents:        team.New(engine.store, log),
		settings:      configuration.New(engine.store, log),
		library:       knowledge.NewLibrary(engine.store, log),
		documents:     documents,
		memory:        engine.memory,
		objectives:    objectives,
		preferences:   preferences,
		collaboration: engine,
		previews:      runtime.NewPreviews(engine.store, builder, log),
		launcher:      launcher,
		notify:        notify,
		stopEvents:    stopEvents,
	}, nil
}

func rolePreferences(roles func(context.Context) ([]models.Role, error)) exemodels.RolePreferences {
	return func(ctx context.Context, name string, harness models.Harness) ([]string, error) {
		stored, err := roles(ctx)
		if err != nil {
			return nil, err
		}
		for _, role := range stored {
			if role.Name == name {
				return role.Metadata.SkillExclusions[harness], nil
			}
		}
		return nil, nil
	}
}

func (r *issueRuntime) close(ctx context.Context, timeout time.Duration, log logr.Logger) {
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	if r.objectives != nil {
		r.objectives.Close()
	}
	if r.collaboration != nil {
		r.collaboration.runner.Drain()
	}
	closeErr := r.service.Close(shutdown)
	if closeErr != nil {
		log.Error(closeErr, "wait for issue shutdown")
		closeErr = r.service.Close(context.WithoutCancel(shutdown))
	}
	if closeErr != nil {
		log.Error(closeErr, "join issue workers")
	}
	closeDeliveries(ctx, r.deliveries, timeout, log)
	r.stopEvents()
	transportCtx, stopTransport := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer stopTransport()
	if err := r.collaboration.close(transportCtx); err != nil {
		log.Error(err, "close collaboration runtime")
	}
}

func closeDeliveries(ctx context.Context, service delivery.Service, timeout time.Duration, log logr.Logger) {
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	if err := service.Close(shutdown); err != nil {
		log.Error(err, "wait for delivery shutdown")
	}
}
