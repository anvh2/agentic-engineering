package execution_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// survivingSpy models a persistent native process: it inherits a duplicate of
// every worktree lease at launch and keeps it until its session is evicted,
// exactly as a pooled process outlives the turn that started it.
type survivingSpy struct {
	persistentSpy
	held    map[string][]int
	evicted []string
	mu2     sync.Mutex
}

func (s *survivingSpy) Run(ctx context.Context, spec agent.TurnSpec, emit func(agent.Event)) (agent.TurnResult, error) {
	s.mu2.Lock()
	if s.held == nil {
		s.held = map[string][]int{}
	}
	if _, ok := s.held[spec.SessionID]; !ok {
		for _, file := range spec.LeaseFiles {
			if fd, err := unix.Dup(int(file.Fd())); err == nil {
				s.held[spec.SessionID] = append(s.held[spec.SessionID], fd)
			}
		}
	}
	s.mu2.Unlock()
	return s.persistentSpy.Run(ctx, spec, emit)
}

// Evict is what the runner calls to stop a session's process.
func (s *survivingSpy) Evict(id string) {
	s.mu2.Lock()
	defer s.mu2.Unlock()
	for _, fd := range s.held[id] {
		_ = unix.Close(fd)
	}
	delete(s.held, id)
	s.evicted = append(s.evicted, id)
}

func (s *survivingSpy) holding() int {
	s.mu2.Lock()
	defer s.mu2.Unlock()
	return len(s.held)
}

// A native turn that succeeds but delivers no change fails the execution. The
// idle persistent process must not keep the worktree leases, so Start fresh
// works at once, with the earlier worktrees and runs kept.
func TestFreshStartAfterRejectedDeliveryReleasesPersistentSessions(t *testing.T) {
	spy := &survivingSpy{}
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: team.HarnessClaude, ReviewerHarness: team.HarnessClaude, Description: testCriteria,
		Persistent: func(inner collaboration.Adapter) collaboration.Adapter { spy.inner = inner; return spy },
	})
	f.SetSettings(t, teammodel.DesktopSettings{Currency: teammodel.CurrencyUSD, PersistentSessions: teammodel.PersistentSessionsOn})
	f.AssigneeAdapter().Queue(f.Implement(nil)) // submits, changes nothing
	f.Start(t)
	failed := f.Wait(t, issues.PhaseFailed)
	if failed.Error == "" || len(spy.routed()) == 0 {
		t.Fatalf("expected a rejected delivery through the persistent transport: %q %v", failed.Error, spy.routed())
	}
	if spy.holding() != 0 || len(spy.evicted) == 0 {
		t.Fatalf("a failed execution left %d persistent processes holding its worktrees", spy.holding())
	}
	approve(f)
	_, err := f.Service.Start(context.Background(), issues.StartRequest{IssueID: f.IssueID, Fresh: true})
	if errors.Is(err, erp.IssueWorkspaceBusy) {
		t.Fatalf("fresh start refused after terminal cleanup: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	view := f.Wait(t, issues.PhaseInReview)
	if len(view.Runs) <= len(failed.Runs) || view.Runs[0].TurnID != failed.Runs[0].TurnID {
		t.Fatalf("earlier runs were not kept: %d then %d", len(failed.Runs), len(view.Runs))
	}
}

// AEP-08 Attempt 2 ended on exhausted review rounds with both native processes
// idle. That terminal failure must release them too, so the worktree leases are
// free for Start fresh and no idle process outlives its execution.
func TestReviewRoundsExhaustedReleasesPersistentSessions(t *testing.T) {
	spy := &survivingSpy{}
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: team.HarnessClaude, ReviewerHarness: team.HarnessClaude, Description: testCriteria,
		Persistent: func(inner collaboration.Adapter) collaboration.Adapter { spy.inner = inner; return spy },
	})
	f.SetSettings(t, teammodel.DesktopSettings{Currency: teammodel.CurrencyUSD, PersistentSessions: teammodel.PersistentSessionsOn})
	for _, content := range []string{"one\n", "two\n", "three\n"} {
		f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": content}))
		f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, `[]`, nil))
	}
	f.Start(t)
	failed := f.Wait(t, issues.PhaseFailed)
	if failed.Error != erp.IssueReviewRounds.Error() {
		t.Fatalf("expected exhausted rounds: %q", failed.Error)
	}
	if spy.holding() != 0 || len(spy.evicted) < 2 {
		t.Fatalf("exhausted rounds left %d processes holding worktrees; evicted %v", spy.holding(), spy.evicted)
	}
}
