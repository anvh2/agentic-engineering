package execution_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// persistentSpy stands in for the persistent transport: it records the turns the
// runner routes to it and answers them through the mock adapter, labelled with
// the transport it claims to have used.
type persistentSpy struct {
	inner    collaboration.Adapter
	kind     agent.Kind
	mu       sync.Mutex
	sessions []string
	fallback string
	seen     map[string]bool   // sessions that already have a live process
	configs  map[string]string // access configuration held by that process
}

func (p *persistentSpy) Kind() agent.Kind {
	if p.kind != "" {
		return p.kind
	}
	return agent.Claude
}

func (p *persistentSpy) Run(ctx context.Context, spec agent.TurnSpec, emit func(agent.Event)) (agent.TurnResult, error) {
	p.mu.Lock()
	p.sessions = append(p.sessions, spec.SessionID)
	p.mu.Unlock()
	result, err := p.inner.Run(ctx, spec, emit)
	result.Transport, result.UsageUnverified = agent.TransportPersistent, true
	p.mu.Lock()
	if p.seen == nil {
		p.seen = map[string]bool{}
		p.configs = map[string]string{}
	}
	access := strings.Join(spec.AddDirs, "\x00")
	result.ProcessReused = p.seen[spec.SessionID] && p.configs[spec.SessionID] == access
	p.seen[spec.SessionID], p.configs[spec.SessionID] = true, access
	p.mu.Unlock()
	if p.fallback != "" {
		result.Transport, result.FallbackReason = agent.TransportFallback, p.fallback
	}
	return result, err
}

func (p *persistentSpy) routed() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.sessions...)
}

func persistentFixture(t *testing.T, spy *persistentSpy) *execfixture.Fixture {
	return execfixture.New(t, execfixture.Options{
		AssigneeHarness: team.HarnessClaude, ReviewerHarness: team.HarnessClaude, Description: testCriteria,
		Persistent: func(inner collaboration.Adapter) collaboration.Adapter { spy.inner = inner; return spy },
	})
}

func approve(f *execfixture.Fixture) {
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Claude)))
}

// The default is the unchanged per-turn path: the Director opts in.
func TestPersistentSessionsAreOffByDefault(t *testing.T) {
	spy := &persistentSpy{}
	f := persistentFixture(t, spy)
	approve(f)
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	if got := spy.routed(); len(got) != 0 {
		t.Fatalf("no turn may use a persistent process unless the Director opted in: %v", got)
	}
	for _, run := range view.Runs {
		if run.Transport != "" {
			t.Fatalf("a per-turn run reports no persistent transport: %+v", run)
		}
	}
}

// Developer and Reviewer run in their own sessions, so each keeps its own process.
func TestPersistentSessionsRouteEachRoleThroughItsOwnSession(t *testing.T) {
	spy := &persistentSpy{}
	f := persistentFixture(t, spy)
	f.SetSettings(t, teammodel.DesktopSettings{Currency: teammodel.CurrencyUSD, PersistentSessions: teammodel.PersistentSessionsOn})
	approve(f)
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	routed := spy.routed()
	if len(routed) < 2 || routed[0] == "" || routed[0] == routed[len(routed)-1] {
		t.Fatalf("each role must use its own session: %v", routed)
	}
	for _, run := range view.Runs {
		if run.Transport != agent.TransportPersistent || !run.UsageUnverified {
			t.Fatalf("the run must say how it ran and that its usage scope is unverified: %+v", run)
		}
	}
	spend, err := f.Core.ObjectiveSpend(t.Context(), view.ObjectiveID)
	if err != nil || spend.ReportedRecords != 0 || spend.TurnsWithoutUsage == 0 {
		t.Fatalf("usage of unknown scope must not enter per-turn spend: %+v %v", spend, err)
	}
}

func TestPersistentCodexRoutesBothRolesWithoutSharingSessions(t *testing.T) {
	spy := &persistentSpy{kind: agent.Codex}
	f := execfixture.New(t, execfixture.Options{AssigneeHarness: team.HarnessCodex, ReviewerHarness: team.HarnessCodex,
		Description: testCriteria, PersistentCodex: func(inner collaboration.Adapter) collaboration.Adapter {
			spy.inner = inner
			return spy
		}})
	f.SetSettings(t, teammodel.DesktopSettings{Currency: teammodel.CurrencyUSD, PersistentSessions: teammodel.PersistentSessionsOn})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	routed := spy.routed()
	if len(routed) < 2 || routed[0] == routed[len(routed)-1] {
		t.Fatalf("Codex roles must have independent native sessions: %v", routed)
	}
	for _, run := range view.Runs {
		if run.Transport != agent.TransportPersistent {
			t.Fatalf("Codex turn did not use the selected transport: %+v", run)
		}
	}
}

func TestPersistentFallbackIsRecordedAndDoesNotFailTheTurn(t *testing.T) {
	spy := &persistentSpy{fallback: "process_gone_before_turn"}
	f := persistentFixture(t, spy)
	f.SetSettings(t, teammodel.DesktopSettings{Currency: teammodel.CurrencyUSD, PersistentSessions: teammodel.PersistentSessionsOn})
	approve(f)
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	found := false
	for _, a := range view.Activity {
		if a.Kind == "session" {
			found = true
		}
	}
	if !found || view.Runs[0].Transport != agent.TransportFallback || view.Runs[0].TransportReason != "process_gone_before_turn" {
		t.Fatalf("a fallback must be visible, with its reason: %+v", view.Runs[0])
	}
}

// A hard budget bounds each native invocation and measures spend from per-turn
// usage; a process that outlives its turn can promise neither, so such a turn
// runs per-turn, and the run records why instead of silently ignoring the opt-in.
func TestPersistentSessionsAreNotUsedUnderAHardBudget(t *testing.T) {
	spy := &persistentSpy{}
	f := persistentFixture(t, spy)
	f.SetSettings(t, teammodel.DesktopSettings{BudgetCents: 1000, Currency: teammodel.CurrencyUSD,
		BudgetEnforcement: teammodel.BudgetEnforcementHard, PersistentSessions: teammodel.PersistentSessionsOn})
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.001))))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	if got := spy.routed(); len(got) != 0 {
		t.Fatalf("a turn under a hard budget cap must not use a persistent process: %v", got)
	}
	for _, run := range view.Runs {
		if run.Transport != agent.TransportFallback || run.TransportReason != "budget_cap" || run.UsageUnverified {
			t.Fatalf("a declined opt-in must be a recorded fallback with verified per-turn usage: %+v", run)
		}
	}
	recorded := false
	for _, a := range view.Activity {
		recorded = recorded || a.Kind == "session" && strings.Contains(a.Text, "budget_cap")
	}
	if !recorded {
		t.Fatalf("the Execution Log must say why the turn ran per-turn: %+v", view.Activity)
	}
}

// Session continuity and process continuity are separate facts. Each persistent
// run records whether it reused its live process or started one, and the
// Execution Log says so, so a smoke test can tell REUSE from a new process that
// resumed the same native session (AEP-08 Attempt 2 could not).
func TestPersistentRunsRecordTheirProcessRoute(t *testing.T) {
	spy := &persistentSpy{}
	f := persistentFixture(t, spy)
	f.SetSettings(t, teammodel.DesktopSettings{Currency: teammodel.CurrencyUSD, PersistentSessions: teammodel.PersistentSessionsOn})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	var routes []string
	for _, run := range view.Runs {
		routes = append(routes, run.Purpose+":"+run.ProcessRoute)
	}
	want := []string{"implement:STARTED", "review:STARTED", "revise:REUSED", "review:REUSED"}
	if strings.Join(routes, ",") != strings.Join(want, ",") {
		t.Fatalf("routes = %v, want %v", routes, want)
	}
	var logged int
	for _, a := range view.Activity {
		if a.Kind == "session" && (strings.Contains(a.Text, "turn reused a persistent native process") || strings.Contains(a.Text, "turn started a persistent native process")) {
			logged++
		}
	}
	if logged != 4 {
		t.Fatalf("each persistent turn's route must be in the Execution Log: %d", logged)
	}
}
