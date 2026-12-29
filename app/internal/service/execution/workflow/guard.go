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

type TurnLimits struct {
	Duration         time.Duration
	Silence          time.Duration
	RepeatedFailures int
	ToolCalls        int
}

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

type turnStop struct {
	code   erp.Code
	limit  string
	detail string
}

func (t *turnStop) Error() string { return t.limit + ": " + t.detail }
func (t *turnStop) Unwrap() error { return t.code }

type turnGuard struct {
	limits  TurnLimits
	cancel  context.CancelFunc
	silence bool

	mu       sync.Mutex
	calls    *agent.CallTracker
	failures map[string]int
	heard    time.Time
	stopped  *turnStop
	ended    bool
	resting  bool
	worked   time.Duration
	since    time.Time
	duration *time.Timer
	quiet    *time.Timer
}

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
			return
		}
		g.stopLocked(erp.TurnTimeReached, "turn duration", "ran for "+limits.Duration.String())
	})
	if g.silence {
		g.quiet = time.AfterFunc(limits.Silence, g.silent)
	}
	return ctx, g
}

func (g *turnGuard) runningTools() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls.Running()
}

func (g *turnGuard) silent() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.resting || g.calls.Running() > 0 || time.Since(g.heard) < g.limits.Silence {
		return
	}
	g.stopLocked(erp.TurnSilent, "silence", "reported nothing for "+g.limits.Silence.String()+" with no tool call running")
}

func (g *turnGuard) observe(event agent.Event, observations []agent.Observation) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended || g.stopped != nil {
		return
	}
	if agent.EndsTurn(event) {
		g.restLocked()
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
			clear(g.failures)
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
	elapsed  = regexp.MustCompile(`\d+(\.\d+)?(ms|s)\b`)
	exitLine = regexp.MustCompile(`^Exit code \d+\s*`)
)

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

func (g *turnGuard) end() *turnStop {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.endLocked()
	g.cancel()
	return g.stopped
}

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
