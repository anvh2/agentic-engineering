package workflow

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// TurnLimits bound one native turn. A turn that passes one is interrupted like
// a Stop: its partial work is captured, its credential is revoked, and the
// issue waits for the Director. Nothing restarts it automatically. Zero selects
// the default.
type TurnLimits struct {
	// Duration bounds the whole turn, whatever it is doing.
	Duration time.Duration
	// Silence bounds how long the harness may report nothing while no tool call
	// is running. A long build or test is a running call, never silence.
	Silence time.Duration
	// RepeatedFailures is how many times one command may fail with the same
	// output and no edit in between.
	RepeatedFailures int
	// ToolCalls is how many tool calls one turn may make.
	ToolCalls int
}

// DefaultTurnLimits are the limits of a service that configures none.
var DefaultTurnLimits = TurnLimits{
	Duration:         60 * time.Minute,
	Silence:          10 * time.Minute,
	RepeatedFailures: 3,
	ToolCalls:        200,
}

func (l TurnLimits) withDefaults() TurnLimits {
	if l.Duration <= 0 {
		l.Duration = DefaultTurnLimits.Duration
	}
	if l.Silence <= 0 {
		l.Silence = DefaultTurnLimits.Silence
	}
	if l.RepeatedFailures <= 0 {
		l.RepeatedFailures = DefaultTurnLimits.RepeatedFailures
	}
	if l.ToolCalls <= 0 {
		l.ToolCalls = DefaultTurnLimits.ToolCalls
	}
	return l
}

// turnStop is the limit that ended a turn. Its text names measurements only,
// never a command or its output.
type turnStop struct {
	code   erp.Code
	limit  string
	detail string
}

func (t *turnStop) Error() string { return t.limit + ": " + t.detail }
func (t *turnStop) Unwrap() error { return t.code }

// turnGuard enforces TurnLimits on one turn from what its harness reports.
type turnGuard struct {
	limits TurnLimits
	cancel context.CancelFunc
	// silence is off for a harness whose stream can omit a running command:
	// its silence does not show that nothing is happening.
	silence bool

	mu       sync.Mutex
	calls    *agent.CallTracker
	failures map[string]int
	heard    time.Time // when the harness last reported anything
	stopped  *turnStop
	ended    bool
	// resting is set between a result and the work that continues the turn
	// after it. Waiting for a background command is not work, so no limit runs;
	// worked is the working time before the rest, and since when it last began.
	resting  bool
	worked   time.Duration
	since    time.Time
	duration *time.Timer
	quiet    *time.Timer
}

// guardTurn starts enforcing the limits on a turn that runs with the returned
// context. The caller must call end when the turn has returned.
func guardTurn(ctx context.Context, harness agent.Kind, limits TurnLimits) (context.Context, *turnGuard) {
	ctx, cancel := context.WithCancel(ctx)
	g := &turnGuard{
		limits:   limits,
		cancel:   cancel,
		silence:  harness == agent.Claude,
		calls:    agent.NewCallTracker(),
		failures: map[string]int{},
		heard:    time.Now(),
		since:    time.Now(),
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.duration = time.AfterFunc(limits.Duration, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.resting {
			return // the timer fired while the turn was being suspended
		}
		g.stopLocked(erp.TurnTimeReached, "turn duration", "ran for "+limits.Duration.String())
	})
	if g.silence {
		g.quiet = time.AfterFunc(limits.Silence, g.silent)
	}
	return ctx, g
}

func (g *turnGuard) silent() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.resting || g.calls.Running() > 0 || time.Since(g.heard) < g.limits.Silence {
		return // the next event, such as the end of the call, starts the timer again
	}
	g.stopLocked(erp.TurnSilent, "silence", "reported nothing for "+g.limits.Silence.String()+" with no tool call running")
}

// observe reads one native event and the actions it completed.
func (g *turnGuard) observe(event agent.Event, observations []agent.Observation) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended || g.stopped != nil {
		return
	}
	if agent.EndsTurn(event) {
		g.restLocked() // a finished turn cannot pass a limit any more
		return
	}
	if g.resting {
		if !agent.ContinuesTurn(event) {
			return
		}
		g.resumeLocked()
	}
	g.calls.Observe(event)
	if g.quiet != nil {
		g.heard = time.Now()
		g.quiet.Reset(g.limits.Silence)
	}
	if n := g.calls.Started(); n > g.limits.ToolCalls {
		g.stopLocked(erp.TurnToolCallsReached, "tool calls", "made more than "+strconv.Itoa(g.limits.ToolCalls)+" tool calls")
		return
	}
	for _, o := range observations {
		if o.Kind == agent.ObservedEdit && !o.Failed {
			clear(g.failures) // the next run of a command tests something new
			continue
		}
		key, ok := failureKey(o)
		if !ok {
			continue
		}
		g.failures[key]++
		if n := g.failures[key]; n >= g.limits.RepeatedFailures {
			g.stopLocked(erp.TurnFailureRepeated, "repeated failure",
				fmt.Sprintf("the same command failed %d times with the same output and no edit in between", n))
			return
		}
	}
}

var (
	elapsed = regexp.MustCompile(`\d+(\.\d+)?(ms|s)\b`)
	// exitLine is how Claude Code states the exit code in front of the output.
	exitLine = regexp.MustCompile(`^Exit code \d+\s*`)
)

// failureKey identifies a failed command by what it ran and reported, apart
// from how long it took. A failure without output is left out: a probe that
// waits for a server, or a search that finds nothing, fails that way in
// ordinary work. So is a command read from a record after the fact.
func failureKey(o agent.Observation) (string, bool) {
	if o.Kind != agent.ObservedCommand || !o.Failed || o.Source == agent.CommandSourceRollout {
		return "", false
	}
	output := exitLine.ReplaceAllString(o.Output, "")
	if output == "" {
		return "", false
	}
	code := "none"
	if o.ExitCode != nil {
		code = strconv.Itoa(*o.ExitCode)
	}
	return o.Command + "\x00" + code + "\x00" + elapsed.ReplaceAllString(output, "T"), true
}

func (g *turnGuard) stopLocked(code erp.Code, limit, detail string) {
	if g.ended || g.stopped != nil {
		return
	}
	g.stopped = &turnStop{code: code, limit: limit, detail: detail}
	g.cancel()
}

// end stops enforcing and returns the limit that interrupted the turn, if any.
func (g *turnGuard) end() *turnStop {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.endLocked()
	g.cancel()
	return g.stopped
}

// restLocked suspends the limits at a result.
func (g *turnGuard) restLocked() {
	if g.resting {
		return
	}
	g.resting = true
	g.worked += time.Since(g.since)
	g.duration.Stop()
	if g.quiet != nil {
		g.quiet.Stop()
	}
}

// resumeLocked enforces the limits again on a turn that continues. Its calls,
// failures and working time add to those before the result.
func (g *turnGuard) resumeLocked() {
	g.resting, g.since = false, time.Now()
	g.duration.Reset(max(g.limits.Duration-g.worked, 0))
	if g.quiet != nil {
		g.quiet.Reset(g.limits.Silence)
	}
}

func (g *turnGuard) endLocked() {
	g.ended = true
	g.duration.Stop()
	if g.quiet != nil {
		g.quiet.Stop()
	}
}
