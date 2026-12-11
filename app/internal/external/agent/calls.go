package agent

import "encoding/json"

// CallTracker follows the native tool calls of one turn from its event stream.
// It is not safe for concurrent use.
type CallTracker struct {
	started map[string]bool // call ID to whether it still runs
	count   int
	running int
}

// NewCallTracker returns a tracker for one turn.
func NewCallTracker() *CallTracker { return &CallTracker{started: map[string]bool{}} }

// Started is the number of tool calls the stream has shown.
func (t *CallTracker) Started() int { return t.count }

// Running is the number of calls the stream shows as started and not finished.
func (t *CallTracker) Running() int { return t.running }

// Observe reads one native event.
func (t *CallTracker) Observe(event Event) {
	event = DecodeEvent(event)
	if message := event.claudeMessage(); message != nil {
		for _, block := range message.Blocks {
			switch {
			case event.Type == "assistant" && block.Type == "tool_use":
				t.start(block.ID)
			case event.Type == "user" && block.Type == "tool_result":
				t.finish(block.ToolUseID)
			}
		}
		return
	}
	if event.item == nil {
		return
	}
	switch event.item.Type {
	case "command_execution", "file_change", "mcp_tool_call", "web_search":
	default:
		return
	}
	if event.item.ID == "" {
		// Without an ID only the completion identifies a distinct call.
		if event.Type == "item.completed" {
			t.count++
		}
		return
	}
	// A harness may report only the completion of a short call.
	t.start(event.item.ID)
	if event.Type == "item.completed" {
		t.finish(event.item.ID)
	}
}

func (t *CallTracker) start(id string) {
	if _, seen := t.started[id]; id == "" || seen {
		return
	}
	t.started[id] = true
	t.count++
	t.running++
}

func (t *CallTracker) finish(id string) {
	if t.started[id] {
		t.started[id] = false
		t.running--
	}
}

// EndsTurn reports whether the event is the harness's own end of the turn.
func EndsTurn(event Event) bool {
	switch event.Type {
	case "result", "turn.completed", "turn.failed":
		return true
	}
	return false
}

// ContinuesTurn reports whether a Claude event that follows the end of its turn
// shows the harness working on: a background command or a wake-up called the
// session back, and another result will follow. A sub-agent that still runs in
// the background is not the turn's own work.
func ContinuesTurn(event Event) bool {
	if event.Type != "assistant" && event.Type != "system" {
		return false
	}
	var header struct {
		Subtype         string  `json:"subtype"`
		ParentToolUseID *string `json:"parent_tool_use_id"`
	}
	if json.Unmarshal(event.Raw, &header) != nil {
		return false
	}
	return event.Type == "assistant" && header.ParentToolUseID == nil || header.Subtype == "init"
}
