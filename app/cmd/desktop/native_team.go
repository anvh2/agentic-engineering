package main

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"sync"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	"github.com/anvh2/agentic-engineering/app/internal/handler/desktop"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
)

type nativeTeam struct {
	registry *team.Registry
	mu       sync.RWMutex
	paths    map[string]string
}

func (r *nativeTeam) replace(req desktop.TeamSync) []team.Rejection {
	r.mu.Lock()
	r.paths = maps.Clone(req.HarnessPaths)
	r.mu.Unlock()
	return r.registry.Replace(req.Agents)
}

// resolveHarness finds the harness executable and verifies its native login.
func (r *nativeTeam) resolve(ctx context.Context, harness string) (agent.Binary, error) {
	if err := ctx.Err(); err != nil {
		return agent.Binary{}, err
	}
	r.mu.RLock()
	override := r.paths[harness]
	r.mu.RUnlock()
	status := discovery.Scan(ctx, harness, override)
	if status.State != "Connected" {
		return agent.Binary{}, fmt.Errorf("%s native login not verified: %s", harness, status.Diagnostic)
	}
	path, err := filepath.EvalSymlinks(status.Path)
	if err != nil {
		return agent.Binary{}, fmt.Errorf("resolve %s executable: %w", harness, err)
	}
	kind := agent.Claude
	if harness == team.HarnessCodex {
		kind = agent.Codex
	}
	return agent.Binary{Kind: kind, Path: path, Version: status.Version}, nil
}
