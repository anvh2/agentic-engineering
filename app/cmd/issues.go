package cmd

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/handler/desktop"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
)

type issueRuntime struct {
	service       *issues.Service
	agents        *team.Registry
	collaboration *collaborationRuntime
	stopEvents    func()
}

func startIssues(ctx context.Context, cfg config.Config, log logr.Logger, native *nativeTeam, notification ...func(string)) (*issueRuntime, error) {
	collaboration, err := startCollaboration(ctx, cfg, log)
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
	agents := team.NewRegistry(collaboration.store, log.WithName("team")).WithRoleLoader(knowledge.LoadRoles)
	paths, err := agents.HarnessPaths(ctx, nil, false)
	if err != nil {
		stopEvents()
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(fmt.Errorf("load harness settings: %w", err), collaboration.close(cleanup))
	}
	native.configure(paths)
	serviceConfig := issues.Config{
		Turns:        collaboration.runner,
		ProbeTimeout: cfg.ProbeTimeout,
		Store:        collaboration.service,
		Board:        collaboration.store,
		Durable:      collaboration.store,
		Events:       collaboration.events,
		Agents:       agents,
		Context:      issues.NewContextBuilder(collaboration.store),
		Knowledge:    issues.LoadAgentKnowledge,
		Harness:      harnessResolver(native),
		EvidenceDir:  filepath.Join(cfg.DataDir, "evidence"),
		Notify:       notify,
		Log:          log,
		Tracer:       collaboration.observability.tracer(),
		Settings:     collaboration.store.DesktopSettings,
	}
	service, err := issues.New(ctx, serviceConfig)
	if err != nil {
		stopEvents()
		// Startup can fail after Wails has cancelled its context.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(fmt.Errorf("create issue service: %w", err), collaboration.close(cleanup))
	}
	collaboration.runner.OnMessage(service.ObjectiveChanged)
	if recorder := collaboration.observability.tracer(); recorder != nil {
		reconcileCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		if n, err := recorder.Reconcile(reconcileCtx, collaboration.observability.store, service.TraceResolver(reconcileCtx)); err != nil {
			log.Error(err, "reconcile execution traces")
		} else if n > 0 {
			log.Info("finalized execution traces left open by an earlier run", "count", n)
		}
		cancel()
	}
	return &issueRuntime{service: service, agents: agents, collaboration: collaboration, stopEvents: stopEvents}, nil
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
	r.stopEvents()
	// Give the transport a full cleanup budget after draining issue workers.
	transportCtx, stopTransport := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer stopTransport()
	if err := r.collaboration.close(transportCtx); err != nil {
		log.Error(err, "close collaboration runtime")
	}
}
