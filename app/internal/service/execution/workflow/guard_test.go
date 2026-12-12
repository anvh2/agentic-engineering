package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// guarded drives a turnGuard with a harness's native events.
type guarded struct {
	guard    *turnGuard
	ctx      context.Context
	observer *agent.Observer
	calls    int
}

func newGuarded(ctx context.Context, kind agent.Kind) *guarded {
	ctx, guard := guardTurn(ctx, kind, DefaultTurnLimits)
	return &guarded{guard: guard, ctx: ctx, observer: agent.NewObserver(kind)}
}

func (g *guarded) event(kind string, value map[string]any) {
	value["type"] = kind
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	event := agent.DecodeEvent(agent.Event{Type: kind, Raw: raw})
	g.guard.observe(event, g.observer.Observe(event))
}

func (g *guarded) blocks(kind string, block map[string]any) {
	g.event(kind, map[string]any{"message": map[string]any{"content": []map[string]any{block}}})
}

func (g *guarded) use(tool string, input map[string]any) string {
	g.calls++
	id := fmt.Sprintf("toolu_%d", g.calls)
	g.blocks("assistant", map[string]any{"type": "tool_use", "id": id, "name": tool, "input": input})
	return id
}

func (g *guarded) result(id, output string, failed bool) {
	g.blocks("user", map[string]any{"type": "tool_result", "tool_use_id": id, "content": output, "is_error": failed})
}

func (g *guarded) run(command, output string, failed bool) {
	g.result(g.use("Bash", map[string]any{"command": command}), output, failed)
}

// wantStop ends the guard and checks which limit, if any, stopped the turn.
func (g *guarded) wantStop(t *testing.T, want error) {
	t.Helper()
	cancelled := g.ctx.Err() != nil
	stop := g.guard.end()
	if want == nil {
		if stop != nil || cancelled {
			t.Fatalf("stopped by %v, cancelled = %t; want the turn left alone", stop, cancelled)
		}
		return
	}
	if stop == nil || !errors.Is(stop, want) || !cancelled {
		t.Fatalf("stop = %v, cancelled = %t; want %v", stop, cancelled, want)
	}
}

func TestTurnGuardTime(t *testing.T) {
	limits := DefaultTurnLimits
	for name, test := range map[string]struct {
		kind agent.Kind
		work func(*guarded)
		want error
	}{
		"nothing reported": {
			kind: agent.Claude,
			work: func(*guarded) { time.Sleep(limits.Silence + time.Second) },
			want: erp.TurnSilent,
		},
		"reports just in time": {
			kind: agent.Claude,
			work: func(g *guarded) {
				for range 5 {
					time.Sleep(limits.Silence - time.Second)
					g.event("system", map[string]any{})
				}
			},
		},
		"a build that runs longer than the silence limit": {
			kind: agent.Claude,
			work: func(g *guarded) {
				id := g.use("Bash", map[string]any{"command": "go test -race ./..."})
				time.Sleep(4 * limits.Silence)
				g.result(id, "ok", false)
				time.Sleep(limits.Silence / 2)
			},
		},
		"nothing reported after a long build": {
			kind: agent.Claude,
			work: func(g *guarded) {
				id := g.use("Bash", map[string]any{"command": "go test -race ./..."})
				time.Sleep(2 * limits.Silence)
				g.result(id, "ok", false)
				time.Sleep(limits.Silence + time.Second)
			},
			want: erp.TurnSilent,
		},
		// Codex can run a command its stream does not show.
		"a harness whose silence proves nothing": {
			kind: agent.Codex,
			work: func(*guarded) { time.Sleep(3 * limits.Silence) },
		},
		"the whole turn is too long": {
			kind: agent.Codex,
			work: func(*guarded) { time.Sleep(limits.Duration + time.Second) },
			want: erp.TurnTimeReached,
		},
		"a command that never ends": {
			kind: agent.Claude,
			work: func(g *guarded) {
				g.use("Bash", map[string]any{"command": "sleep infinity"})
				time.Sleep(limits.Duration + time.Second)
			},
			want: erp.TurnTimeReached,
		},
		"a finished turn that is slow to exit": {
			kind: agent.Claude,
			work: func(g *guarded) {
				g.event("result", map[string]any{})
				time.Sleep(2 * limits.Duration)
			},
		},
		// Benchmark V1, T03-C1 (#185): 43 minutes of work, a result, 20 minutes
		// of waiting for a background test run, and then 40 seconds of work.
		"a turn that waits for a background command and works on": {
			kind: agent.Claude,
			work: func(g *guarded) {
				for range 43 {
					time.Sleep(time.Minute)
					g.event("system", map[string]any{})
				}
				g.event("result", map[string]any{})
				time.Sleep(20 * time.Minute)
				g.event("system", map[string]any{"subtype": "task_updated"})
				g.event("assistant", map[string]any{"parent_tool_use_id": "toolu_background_agent"})
				time.Sleep(limits.Silence + time.Second)
				g.event("system", map[string]any{"subtype": "init"})
				g.run("cat result.txt", "ok", false)
				time.Sleep(40 * time.Second)
				g.event("result", map[string]any{})
				time.Sleep(limits.Duration)
			},
		},
		"a continuation that goes silent": {
			kind: agent.Claude,
			work: func(g *guarded) {
				g.event("result", map[string]any{})
				g.event("system", map[string]any{"subtype": "init"})
				time.Sleep(limits.Silence + time.Second)
			},
			want: erp.TurnSilent,
		},
		"work before and after a result that is too long together": {
			kind: agent.Claude,
			work: func(g *guarded) {
				for range 2 {
					g.event("system", map[string]any{"subtype": "init"})
					g.use("Bash", map[string]any{"command": "sleep 2000"})
					time.Sleep(limits.Duration/2 + time.Second)
					g.event("result", map[string]any{})
				}
			},
			want: erp.TurnTimeReached,
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g := newGuarded(t.Context(), test.kind)
				test.work(g)
				synctest.Wait()
				g.wantStop(t, test.want)
			})
		})
	}
}

func TestTurnGuardRepetition(t *testing.T) {
	missing := "Exit code 127\ngolangci-lint: command not found"
	for name, test := range map[string]struct {
		work func(*guarded)
		want error
	}{
		"the same failure again and again": {
			work: func(g *guarded) {
				for range 3 {
					g.run("golangci-lint run ./...", missing, true)
					g.run("cat README.md", "text", false)
				}
			},
			want: erp.TurnFailureRepeated,
		},
		"only the time differs": {
			work: func(g *guarded) {
				for i := range 3 {
					g.run("go test ./x", fmt.Sprintf("Exit code 1\n--- FAIL: TestX (0.0%ds)\nFAIL\tx\t1.%d50s", i, i), true)
				}
			},
			want: erp.TurnFailureRepeated,
		},
		"twice": {
			work: func(g *guarded) {
				g.run("golangci-lint run ./...", missing, true)
				g.run("golangci-lint run ./...", missing, true)
			},
		},
		// Recorded in a successful run: each failure followed another edit.
		"edits in between": {
			work: func(g *guarded) {
				for range 6 {
					g.result(g.use("Edit", map[string]any{"file_path": "pool.go"}), "done", false)
					g.run("go vet ./acpclient", "Exit code 1\nvet: pool.go:93:8: unknown field", true)
				}
			},
		},
		"a refused edit changes nothing": {
			work: func(g *guarded) {
				for range 3 {
					g.result(g.use("Edit", map[string]any{"file_path": "pool.go"}), "no match", true)
					g.run("go vet ./acpclient", "Exit code 1\nvet: pool.go:93:8: unknown field", true)
				}
			},
			want: erp.TurnFailureRepeated,
		},
		"a different failure each time": {
			work: func(g *guarded) {
				for i := range 6 {
					g.run("go vet ./acpclient", fmt.Sprintf("Exit code 1\nvet: pool.go:%d:8: unknown field", 90+i), true)
				}
			},
		},
		"waiting for a server": {
			work: func(g *guarded) {
				for range 20 {
					g.run("curl -s localhost:8080", "Exit code 7", true)
				}
			},
		},
		"as many calls as allowed": {
			work: func(g *guarded) {
				for range DefaultTurnLimits.ToolCalls {
					g.use("Read", map[string]any{"file_path": "a.go"})
				}
			},
		},
		"one call too many": {
			work: func(g *guarded) {
				for range DefaultTurnLimits.ToolCalls + 1 {
					g.use("Read", map[string]any{"file_path": "a.go"})
				}
			},
			want: erp.TurnToolCallsReached,
		},
		"one call too many after a result": {
			work: func(g *guarded) {
				for range DefaultTurnLimits.ToolCalls {
					g.use("Read", map[string]any{"file_path": "a.go"})
				}
				g.event("result", map[string]any{})
				g.use("Read", map[string]any{"file_path": "a.go"})
			},
			want: erp.TurnToolCallsReached,
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := newGuarded(t.Context(), agent.Claude)
			test.work(g)
			g.wantStop(t, test.want)
		})
	}
}

func TestTurnGuardStopIsNotALimit(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	g := newGuarded(ctx, agent.Claude)
	cancel()
	if stop := g.guard.end(); stop != nil {
		t.Fatalf("a Director's Stop is reported as %v", stop)
	}
}
