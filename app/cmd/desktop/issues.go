package main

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
)

type issueRuntime struct {
	service       *issues.Service
	collaboration *collaborationRuntime
	stopEvents    func()
}

func startIssues(ctx context.Context, cfg config.Config, log logr.Logger, team *nativeTeam) (*issueRuntime, error) {
	collaboration, err := startCollaboration(ctx, cfg, log)
	if err != nil {
		return nil, err
	}
	events, stopEvents := desktop.StartIssueEvents(ctx)
	serviceConfig := issues.Config{
		Turns:       collaboration.runner,
		Store:       collaboration.service,
		Agents:      team.registry,
		Knowledge:   issues.LoadAgentKnowledge,
		Harness:     team.resolve,
		EvidenceDir: filepath.Join(cfg.DataDir, "evidence"),
		Notify:      events.Notify,
		Log:         log,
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
	return &issueRuntime{service: service, collaboration: collaboration, stopEvents: stopEvents}, nil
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
