// Package agentmock provides configurable fake adapters for Claude and Codex
// that run without any native CLI. Tests import this package to control turn
// outcomes, capture specs, and simulate stream events without network or
// subprocess overhead.
package agentmock

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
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
	// Do performs the turn's work after Events are emitted: edit files, call
	// collaboration tools, or block until ctx is cancelled to simulate a long
	// turn. An empty Result.NativeSessionID then takes the turn's session id.
	Do func(ctx context.Context, spec agent.TurnSpec) error
	// Observe runs before the turn's events are emitted and returns events
	// that describe what it actually did, such as the real exit code of a
	// command the turn ran. Its events follow the static Events.
	Observe func(ctx context.Context, spec agent.TurnSpec) ([]agent.Event, error)
	// Usage computes the turn's usage once its session is known, so cumulative
	// harness reports can be built from what the same session reported before.
	Usage func(spec agent.TurnSpec) []agent.Usage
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
	a.Queue(Response{
		Result: agent.TurnResult{
			NativeSessionID: nativeSession,
			ToolFailures:    failures,
			NativeError:     agent.ErrCollaborationUnavailable,
		},
	})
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

// SessionID is the native session a turn runs in: the resumed one, the one the
// runtime preassigned, or the harness's own new id.
func SessionID(kind agent.Kind, spec agent.TurnSpec) string {
	if spec.NativeSessionID != "" {
		return spec.NativeSessionID
	}
	if spec.NewSessionID != "" {
		return spec.NewSessionID
	}
	return fmt.Sprintf("mock-%s-%s", kind, filepath.Base(spec.Workdir))
}

// Specs returns the specs of all Run invocations in order.
func (a *Adapter) Specs() []agent.TurnSpec {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.Received)
}

// SessionEvent announces the native session, as both CLIs do first.
func SessionEvent(session string) agent.Event {
	raw, _ := json.Marshal(map[string]any{"type": "system", "session_id": session})
	return agent.Event{Seq: 1, Type: "system", NativeID: session, Raw: raw}
}

// CommandEvents are the native events of one finished shell command in the
// given harness's stream format, starting at seq.
func CommandEvents(kind agent.Kind, seq int, command string, success bool) []agent.Event {
	event := func(seq int, name string, value map[string]any) agent.Event {
		raw, _ := json.Marshal(value)
		return agent.Event{Seq: seq, Type: name, Raw: raw}
	}
	if kind == agent.Codex {
		status, code := "completed", 0
		if !success {
			status, code = "failed", 1
		}
		return []agent.Event{event(seq, "item.completed", map[string]any{
			"type": "item.completed",
			"item": map[string]any{
				"type":      "command_execution",
				"command":   command,
				"status":    status,
				"exit_code": code,
			},
		})}
	}
	id := fmt.Sprintf("toolu_%d", seq)
	result := "ok"
	if !success {
		result = "Exit code 1"
	}
	// Claude reports no exit code when a command succeeds.
	return []agent.Event{
		event(seq, "assistant", map[string]any{
			"type": "assistant",
			"message": map[string]any{"content": []map[string]any{
				{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": command}},
			}},
		}),
		event(seq+1, "user", map[string]any{
			"type": "user",
			"message": map[string]any{"content": []map[string]any{
				{"type": "tool_result", "tool_use_id": id, "content": result, "is_error": !success},
			}},
		}),
	}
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
	events := resp.Events
	if resp.Observe != nil {
		observed, err := resp.Observe(ctx, spec)
		if err != nil {
			return agent.TurnResult{}, err
		}
		events = append(append([]agent.Event(nil), events...), observed...)
	}
	if resp.Do != nil {
		// Scripted turns announce the session first, as both CLIs do.
		session := resp.Result.NativeSessionID
		if session == "" {
			session = SessionID(a.KindValue, spec)
		}
		events = append([]agent.Event{SessionEvent(session)}, events...)
		for i := range events {
			events[i].Seq = i + 1
		}
	}
	for _, ev := range events {
		if emit != nil {
			emit(ev)
		}
	}
	if resp.Do != nil {
		if resp.Result.NativeSessionID == "" {
			resp.Result.NativeSessionID = SessionID(a.KindValue, spec)
		}
		err := resp.Do(ctx, spec)
		// A cancelled native turn reports its session and no failure.
		if ctx.Err() != nil {
			return agent.TurnResult{NativeSessionID: resp.Result.NativeSessionID, Interrupted: true}, nil
		}
		if err != nil {
			return agent.TurnResult{}, err
		}
	}
	if resp.Err != nil {
		return agent.TurnResult{}, resp.Err
	}
	if resp.Usage != nil {
		resp.Result.Usage = resp.Usage(spec)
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

// InitEvent is Claude's first stream event, which names the model the CLI
// actually resolved. It is what an effective-model check observes.
func InitEvent(session, model string) agent.Event {
	raw, _ := json.Marshal(map[string]any{"type": "system", "subtype": "init", "session_id": session, "model": model})
	return agent.Event{Seq: 1, Type: "system", NativeID: session, Raw: raw}
}
