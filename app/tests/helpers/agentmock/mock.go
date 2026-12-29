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

type Response struct {
	Result  agent.TurnResult
	Err     error
	Events  []agent.Event
	Do      func(ctx context.Context, spec agent.TurnSpec) error
	Observe func(ctx context.Context, spec agent.TurnSpec) ([]agent.Event, error)
	Usage   func(spec agent.TurnSpec) []agent.Usage
}

type Adapter struct {
	KindValue agent.Kind

	mu       sync.Mutex
	queue    []Response
	Received []agent.TurnSpec
}

func NewClaude() *Adapter { return &Adapter{KindValue: agent.Claude} }

func NewCodex() *Adapter { return &Adapter{KindValue: agent.Codex} }

func (a *Adapter) Kind() agent.Kind { return a.KindValue }

func (a *Adapter) Queue(r Response) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.queue = append(a.queue, r)
}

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

func (a *Adapter) QueueError(err error) { a.Queue(Response{Err: err}) }

func (a *Adapter) QueueInterrupted() {
	a.Queue(Response{Result: agent.TurnResult{Interrupted: true}})
}

func (a *Adapter) QueueNativeError(msg string) {
	a.Queue(Response{Result: agent.TurnResult{NativeError: msg, NativeSessionID: "mock-session"}})
}

func (a *Adapter) QueueToolFailures(nativeSession string, failures int) {
	a.Queue(Response{
		Result: agent.TurnResult{
			NativeSessionID: nativeSession,
			ToolFailures:    failures,
			NativeError:     agent.ErrCollaborationUnavailable,
		},
	})
}

func (a *Adapter) Calls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.Received)
}

func (a *Adapter) LastSpec() agent.TurnSpec {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.Received) == 0 {
		return agent.TurnSpec{}
	}
	return a.Received[len(a.Received)-1]
}

func SessionID(kind agent.Kind, spec agent.TurnSpec) string {
	if spec.NativeSessionID != "" {
		return spec.NativeSessionID
	}
	if spec.NewSessionID != "" {
		return spec.NewSessionID
	}
	return fmt.Sprintf("mock-%s-%s", kind, filepath.Base(spec.Workdir))
}

func (a *Adapter) Specs() []agent.TurnSpec {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.Received)
}

func SessionEvent(session string) agent.Event {
	raw, _ := json.Marshal(map[string]any{"type": "system", "session_id": session})
	return agent.Event{Seq: 1, Type: "system", NativeID: session, Raw: raw}
}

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

// EditEvents is a Claude session changing a file with its edit tool.
func EditEvents(seq int, path string) []agent.Event {
	message := func(seq int, name string, block map[string]any) agent.Event {
		raw, _ := json.Marshal(map[string]any{"type": name, "message": map[string]any{"content": []map[string]any{block}}})
		return agent.Event{Seq: seq, Type: name, Raw: raw}
	}
	id := fmt.Sprintf("toolu_%d", seq)
	return []agent.Event{
		message(seq, "assistant", map[string]any{"type": "tool_use", "id": id, "name": "Edit", "input": map[string]any{"file_path": path}}),
		message(seq+1, "user", map[string]any{"type": "tool_result", "tool_use_id": id, "content": "ok"}),
	}
}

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

func (a *Adapter) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.queue = nil
	a.Received = nil
}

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

func InitEvent(session, model string) agent.Event {
	raw, _ := json.Marshal(map[string]any{"type": "system", "subtype": "init", "session_id": session, "model": model})
	return agent.Event{Seq: 1, Type: "system", NativeID: session, Raw: raw}
}
