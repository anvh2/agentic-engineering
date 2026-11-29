// Package agentmock provides configurable fake adapters for Claude and Codex
// that run without any native CLI. Tests import this package to control turn
// outcomes, capture specs, and simulate stream events without network or
// subprocess overhead.
package agentmock

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// Response is the canned outcome of one Run call.
type Response struct {
	// Result is returned verbatim when Err is nil.
	Result agent.TurnResult
	// Err is returned from Run when non-nil (before Result).
	Err error
	// Events are emitted via the emit callback before returning.
	Events []agent.Event
}

// Adapter is a reusable, goroutine-safe fake native adapter. Enqueue
// responses with Queue; Run dequeues them in FIFO order. If the queue is
// empty it falls back to Default, which yields a successful synthetic turn.
type Adapter struct {
	KindValue agent.Kind

	mu       sync.Mutex
	queue    []Response
	Received []agent.TurnSpec // all specs passed to Run, in order
}

// NewClaude returns a mock adapter pretending to be Claude Code.
func NewClaude() *Adapter { return &Adapter{KindValue: agent.Claude} }

// NewCodex returns a mock adapter pretending to be Codex.
func NewCodex() *Adapter { return &Adapter{KindValue: agent.Codex} }

// Kind satisfies the collaboration.Adapter interface.
func (a *Adapter) Kind() agent.Kind { return a.KindValue }

// Queue appends a canned response. Run will return responses in FIFO order.
func (a *Adapter) Queue(r Response) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.queue = append(a.queue, r)
}

// QueueSuccess appends n identical successful turns, each with the given
// native session id and final text.
func (a *Adapter) QueueSuccess(n int, nativeSession, finalText string) {
	for i := range n {
		a.Queue(Response{
			Events: []agent.Event{syntheticEvent(i + 1)},
			Result: agent.TurnResult{
				NativeSessionID: nativeSession,
				FinalText:       finalText,
				ExitCode:        0,
			},
		})
	}
}

// QueueError appends a turn that returns err from Run.
func (a *Adapter) QueueError(err error) { a.Queue(Response{Err: err}) }

// QueueInterrupted appends a turn that returns Interrupted=true.
func (a *Adapter) QueueInterrupted() {
	a.Queue(Response{Result: agent.TurnResult{Interrupted: true}})
}

// QueueNativeError appends a turn whose result carries a NativeError string.
func (a *Adapter) QueueNativeError(msg string) {
	a.Queue(Response{Result: agent.TurnResult{NativeError: msg, NativeSessionID: "mock-session"}})
}

// QueueToolFailures appends a turn that reports n MCP tool failures (all
// failed = collaboration-unavailable semantics).
func (a *Adapter) QueueToolFailures(nativeSession string, failures int) {
	a.Queue(Response{Result: agent.TurnResult{
		NativeSessionID: nativeSession,
		ToolFailures:    failures,
		NativeError:     agent.ErrCollaborationUnavailable,
	}})
}

// Calls returns the number of Run invocations so far.
func (a *Adapter) Calls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.Received)
}

// LastSpec returns the most-recently received TurnSpec, or zero if Run has
// not been called.
func (a *Adapter) LastSpec() agent.TurnSpec {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.Received) == 0 {
		return agent.TurnSpec{}
	}
	return a.Received[len(a.Received)-1]
}

// Run satisfies the collaboration.Adapter interface. It records the spec,
// emits queued events, then returns the queued response. When the queue is
// empty it returns a default successful synthetic turn.
func (a *Adapter) Run(ctx context.Context, spec agent.TurnSpec, emit func(agent.Event)) (agent.TurnResult, error) {
	a.mu.Lock()
	a.Received = append(a.Received, spec)
	var resp Response
	if len(a.queue) > 0 {
		resp, a.queue = a.queue[0], a.queue[1:]
	} else {
		native := spec.NativeSessionID
		if native == "" {
			native = spec.NewSessionID
		}
		if native == "" {
			native = fmt.Sprintf("mock-%s-default", a.KindValue)
		}
		resp = Response{
			Events: []agent.Event{syntheticEvent(1)},
			Result: agent.TurnResult{NativeSessionID: native, FinalText: "mock default response", ExitCode: 0},
		}
	}
	a.mu.Unlock()

	// Respect cancellation before emitting anything.
	if ctx.Err() != nil {
		return agent.TurnResult{Interrupted: true}, nil
	}
	for _, ev := range resp.Events {
		if emit != nil {
			emit(ev)
		}
	}
	if resp.Err != nil {
		return agent.TurnResult{}, resp.Err
	}
	return resp.Result, nil
}

// Reset clears the queue and recorded specs.
func (a *Adapter) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.queue = nil
	a.Received = nil
}

// CollaborationMCPEvent builds a synthetic agent.Event that looks like a
// successful MCP collaboration tool call (send_message, claim_task, …).
func CollaborationMCPEvent(seq int, tool string) agent.Event {
	raw, _ := json.Marshal(map[string]any{
		"type": "item.completed",
		"item": map[string]any{
			"type":   "mcp_tool_call",
			"server": agent.MCPServerName,
			"tool":   tool,
			"status": "completed",
		},
	})
	return agent.Event{Seq: seq, Type: "item.completed", Raw: raw}
}

// CollaborationMCPFailedEvent builds an event for a failed MCP tool call.
func CollaborationMCPFailedEvent(seq int, tool string) agent.Event {
	raw, _ := json.Marshal(map[string]any{
		"type": "item.completed",
		"item": map[string]any{
			"type":   "mcp_tool_call",
			"server": agent.MCPServerName,
			"tool":   tool,
			"status": "failed",
			"error":  map[string]string{"message": "mock tool failure"},
		},
	})
	return agent.Event{Seq: seq, Type: "item.completed", Raw: raw}
}

func syntheticEvent(seq int) agent.Event {
	raw, _ := json.Marshal(map[string]any{"type": "synthetic", "ok": true})
	return agent.Event{Seq: seq, Type: "synthetic", Raw: raw}
}
