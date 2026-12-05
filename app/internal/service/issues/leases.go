package issues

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

func leaseWorkspaces(ctx context.Context, e *execution) ([]*os.File, error) {
	checkouts := append(slices.Clone(e.assignee.checkouts), e.reviewer.checkouts...)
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

// acquireLeases returns the worktree leases an execution works under. The ones
// it kept from its previous run are reused: a persistent native process
// inherited them and still holds them, so opening the files again would see the
// execution's own idle process as a foreign owner. A lease nobody holds is
// acquired as before, so a concurrent execution or a process of another owner
// is still refused.
func (s *Service) acquireLeases(ctx context.Context, e *execution) ([]*os.File, error) {
	s.mu.Lock()
	held := e.retained
	e.retained = nil
	s.mu.Unlock()
	if len(held) == 0 {
		return leaseWorkspaces(ctx, e)
	}
	for _, checkout := range append(slices.Clone(e.assignee.checkouts), e.reviewer.checkouts...) {
		if err := checkout.VerifyBinding(ctx); err != nil {
			s.retainLeases(e, held)
			return nil, fmt.Errorf("%w: %w", erp.IssueWorkspaceChanged, err)
		}
	}
	return held, nil
}

// retainLeases keeps the leases past the run that took them, for as long as
// the execution may have idle native processes that inherited them.
func (s *Service) retainLeases(e *execution, leases []*os.File) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e.retained = append(e.retained, leases...)
}

// closeRetainedLocked gives up the kept leases. Call it once the execution's
// native processes were released, or when it will not continue. s.mu must be
// held.
func (s *Service) closeRetainedLocked(e *execution) error {
	held := e.retained
	e.retained = nil
	return closeLeases(held)
}

// verifyIdle reports a native process that still holds one of the execution's
// worktrees. A worktree whose metadata was removed cannot be leased and is
// skipped: replacing it is what a fresh start is for.
func verifyIdle(e *execution) error {
	checkouts := append(slices.Clone(e.assignee.checkouts), e.reviewer.checkouts...)
	for _, checkout := range checkouts {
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
