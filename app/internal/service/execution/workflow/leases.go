package workflow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// leaseWorkspaces takes the worktree leases a run works under, in a fixed
// order. A worktree another execution or a surviving process still holds is
// refused.
func leaseWorkspaces(ctx context.Context, e *execution) ([]*os.File, error) {
	checkouts := slices.Clone(e.checkouts)
	slices.SortFunc(checkouts, func(a, b workspace.Checkout) int {
		if a.GitDir < b.GitDir {
			return -1
		}
		if a.GitDir > b.GitDir {
			return 1
		}
		return 0
	})
	leases := make([]*os.File, 0, len(checkouts))
	for _, checkout := range checkouts {
		if err := checkout.VerifyBinding(ctx); err != nil {
			return nil, errors.Join(fmt.Errorf("%w: %w", erp.IssueWorkspaceChanged, err), closeLeases(leases))
		}
		lease, err := agent.OpenLease(filepath.Join(checkout.GitDir, "agentic-engineering.lock"))
		if err != nil {
			return nil, errors.Join(fmt.Errorf("%w: %w", erp.IssueWorkspaceBusy, err), closeLeases(leases))
		}
		leases = append(leases, lease)
	}
	return leases, nil
}

// verifyIdle reports a native process that still holds one of the execution's
// worktrees. A worktree whose metadata was removed cannot be leased and is
// skipped: replacing it is what a fresh start is for.
func verifyIdle(e *execution) error {
	for _, checkout := range e.checkouts {
		lease, err := agent.OpenLease(filepath.Join(checkout.GitDir, "agentic-engineering.lock"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%w: %w", erp.IssueWorkspaceBusy, err)
		}
		if err := lease.Close(); err != nil {
			return fmt.Errorf("release workspace lease: %w", err)
		}
	}
	return nil
}

func closeLeases(leases []*os.File) error {
	var err error
	for _, lease := range leases {
		err = errors.Join(err, lease.Close())
	}
	return err
}
