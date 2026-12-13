package agent

import "encoding/json"

type CallTracker struct {
	started map[string]bool
	count   int
	running int
}

func NewCallTracker() *CallTracker { return &CallTracker{started: map[string]bool{}} }

func (t *CallTracker) Started() int { return t.count }

func (t *CallTracker) Running() int { return t.running }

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
		if event.Type == "item.completed" {
			t.count++
		}
		return
	}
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

func EndsTurn(event Event) bool {
	switch event.Type {
	case "result", "turn.completed", "turn.failed":
		return true
	}
	return false
}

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
