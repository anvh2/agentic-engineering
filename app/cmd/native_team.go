package cmd

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"sync"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

type nativeTeam struct {
	mu    sync.RWMutex
	paths map[string]string
}

func (r *nativeTeam) configure(paths map[string]string) {
	r.mu.Lock()
	r.paths = maps.Clone(paths)
	r.mu.Unlock()
}

// resolveHarness finds the harness executable and verifies its native login.
func (r *nativeTeam) resolve(ctx context.Context, harness, model string) (agent.Binary, string, error) {
	if err := ctx.Err(); err != nil {
		return agent.Binary{}, "", err
	}
	r.mu.RLock()
	override := r.paths[harness]
	r.mu.RUnlock()
	status := discovery.Scan(ctx, harness, override)
	if status.State != "Connected" {
		return agent.Binary{}, "", fmt.Errorf("%w: %s: %s", erp.IssueHarnessUnavailable, harness, status.Diagnostic)
	}
	path, err := filepath.EvalSymlinks(status.Path)
	if err != nil {
		return agent.Binary{}, "", fmt.Errorf("resolve %s executable: %w", harness, err)
	}
	kind := agent.Claude
	if harness == teammodel.HarnessCodex {
		kind = agent.Codex
		model, err = discovery.ResolveCodexModel(ctx, path, model)
		var unavailable *discovery.ModelUnavailableError
		if errors.As(err, &unavailable) {
			return agent.Binary{}, "", fmt.Errorf("%w: %w", erp.IssueModelUnavailable, err)
		}
		if err != nil {
			return agent.Binary{}, "", fmt.Errorf("%w: %w", erp.IssueHarnessUnavailable, err)
		}
	} else if model == "Default" {
		model = ""
	}
	return agent.Binary{Kind: kind, Path: path, Version: status.Version}, model, nil
}
