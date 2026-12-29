package agent

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type ObservationKind string

const (
	ObservedText          ObservationKind = "text"
	ObservedCommand       ObservationKind = "command"
	ObservedEdit          ObservationKind = "edit"
	ObservedCollaboration ObservationKind = "collaboration"
	ObservedDenied        ObservationKind = "denied"
)

type Observation struct {
	Kind           ObservationKind
	Tool           string
	Command        string
	Paths          []string
	ExitCode       *int
	Failed         bool
	Succeeded      bool
	Background     bool
	Output         string
	Source         string
	BatchCall      string
	BatchIndex     int
	BatchSize      int
	CommandUnknown bool
	// DurationMillis is the observed start-to-result event latency, not a measured process CPU time.
	DurationMillis *int64
	// CommandID correlates an observed result with its native start event.
	CommandID string
}

const maxObservedOutput = 2 << 10

type Observer struct {
	kind    Kind
	pending map[string]Observation
	started map[string]time.Time
	now     func() time.Time
}

func NewObserver(kind Kind) *Observer {
	return &Observer{kind: kind, pending: map[string]Observation{}, started: map[string]time.Time{}, now: time.Now}
}

func (o *Observer) startCommand(id string) {
	if id != "" && len(o.started) < nativeIDLimit {
		if _, exists := o.started[id]; !exists {
			o.started[id] = o.now()
		}
	}
}

func (o *Observer) commandDuration(id string) *int64 {
	start, ok := o.started[id]
	delete(o.started, id)
	if !ok {
		return nil
	}
	elapsed := o.now().Sub(start)
	if elapsed < 0 {
		return nil
	}
	ms := elapsed.Milliseconds()
	return &ms
}

func (o *Observer) Observe(event Event) []Observation {
	event = DecodeEvent(event)
	if o.kind == Codex {
		return o.codex(event)
	}
	return o.claude(event)
}

func (o *Observer) codex(event Event) []Observation {
	if event.Type == EventCommandReconciled && event.reconciled != nil {
		return []Observation{reconciledObservation(*event.reconciled)}
	}
	if event.Type == "item.started" && event.item != nil && event.item.Type == "command_execution" {
		o.startCommand(event.item.ID)
		return nil
	}
	if event.Type != "item.completed" || event.item == nil {
		return nil
	}
	item := event.item
	if item.Type == "agent_message" && strings.TrimSpace(item.Text) != "" {
		return []Observation{{Kind: ObservedText, Output: tail(item.Text)}}
	}
	failed := item.Status == "failed"
	if item.Type == "command_execution" {
		duration := o.commandDuration(item.ID)
		if item.Status == "declined" {
			return []Observation{{Kind: ObservedDenied, Tool: "shell", Command: item.Command, Failed: true, CommandID: item.ID}}
		}
		failed = failed || (item.ExitCode != nil && *item.ExitCode != 0)
		return []Observation{{
			Kind:           ObservedCommand,
			Tool:           "shell",
			Command:        item.Command,
			ExitCode:       item.ExitCode,
			Failed:         failed,
			Succeeded:      !failed && item.ExitCode != nil,
			Output:         tail(item.Output),
			DurationMillis: duration,
			CommandID:      item.ID,
		}}
	}
	if item.Type == "file_change" {
		paths := make([]string, 0, len(item.Changes))
		for _, change := range item.Changes {
			paths = append(paths, change.Path)
		}
		return []Observation{{Kind: ObservedEdit, Tool: "file_change", Paths: paths, Failed: failed}}
	}
	if item.Type == "mcp_tool_call" && item.Server == MCPServerName {
		return []Observation{{Kind: ObservedCollaboration, Tool: item.Tool, Failed: failed}}
	}
	return nil
}

func reconciledObservation(c RolloutCommand) Observation {
	failed := c.ExitCode != nil && *c.ExitCode != 0
	return Observation{
		Kind:           ObservedCommand,
		Tool:           "shell",
		Command:        c.Command,
		ExitCode:       c.ExitCode,
		Failed:         failed,
		Succeeded:      !failed && c.ExitCode != nil,
		Output:         tail(c.Output),
		Source:         CommandSourceRollout,
		BatchCall:      c.CallID,
		BatchIndex:     c.Index,
		BatchSize:      c.Size,
		CommandUnknown: !c.CommandKnown,
	}
}

type claudeBlock struct {
	Text      string          `json:"text"`
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
	Input     json.RawMessage `json:"input"`
}

func (o *Observer) claude(event Event) []Observation {
	if event.Type != "assistant" && event.Type != "user" {
		return nil
	}
	message := event.claudeMessage()
	if message == nil {
		return nil
	}
	var out []Observation
	for _, block := range message.Blocks {
		if event.Type == "assistant" && block.Type == "text" && strings.TrimSpace(block.Text) != "" {
			out = append(out, Observation{Kind: ObservedText, Output: tail(block.Text)})
		}
		if block.Type == "tool_use" {
			o.claudeStart(block)
			continue
		}
		if block.Type != "tool_result" {
			continue
		}
		observed, ok := o.pending[block.ToolUseID]
		if !ok {
			continue
		}
		delete(o.pending, block.ToolUseID)
		finished := claudeFinish(observed, block)
		if observed.Kind == ObservedCommand {
			duration := o.commandDuration(block.ToolUseID)
			finished.CommandID = block.ToolUseID
			if finished.Kind == ObservedCommand && !finished.Background {
				finished.DurationMillis = duration
			}
		}
		out = append(out, finished)
	}
	return out
}

func (o *Observer) claudeStart(block claudeBlock) {
	var input struct {
		Command      string `json:"command"`
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
		Background   bool   `json:"run_in_background"`
	}
	_ = json.Unmarshal(block.Input, &input)
	prefix := "mcp__" + MCPServerName + "__"
	if block.Name == "Bash" {
		o.startCommand(block.ID)
		o.pending[block.ID] = Observation{
			Kind:       ObservedCommand,
			Tool:       block.Name,
			Command:    input.Command,
			Background: input.Background,
		}
		return
	}
	if block.Name == "Edit" || block.Name == "Write" || block.Name == "NotebookEdit" || block.Name == "MultiEdit" {
		path := input.FilePath
		if path == "" {
			path = input.NotebookPath
		}
		o.pending[block.ID] = Observation{Kind: ObservedEdit, Tool: block.Name, Paths: []string{path}}
		return
	}
	if strings.HasPrefix(block.Name, prefix) {
		o.pending[block.ID] = Observation{Kind: ObservedCollaboration, Tool: strings.TrimPrefix(block.Name, prefix)}
	}
}

var claudeExitCode = regexp.MustCompile(`^Exit code (\d+)`)

var claudeRefusals = []string{"PreToolUse:", "<tool_use_error>", "Claude requested permissions",
	"This Bash command contains multiple operations", "This command requires approval", "Permission to use"}

func claudeFinish(observed Observation, block claudeBlock) Observation {
	text := claudeResultText(block.Content)
	observed.Failed = block.IsError
	if block.IsError {
		for _, refusal := range claudeRefusals {
			if strings.HasPrefix(text, refusal) {
				observed.Kind = ObservedDenied
				observed.Output = tail(text)
				return observed
			}
		}
	}
	if observed.Kind != ObservedCommand {
		return observed
	}
	observed.Output = tail(text)
	observed.Succeeded = !block.IsError && !observed.Background
	if match := claudeExitCode.FindStringSubmatch(text); block.IsError && match != nil {
		if code, err := strconv.Atoi(match[1]); err == nil {
			observed.ExitCode = &code
		}
	}
	return observed
}

func claudeResultText(content json.RawMessage) string {
	var text string
	if err := json.Unmarshal(content, &text); err == nil {
		return text
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(content, &parts); err != nil {
		return ""
	}
	var out []string
	for _, part := range parts {
		out = append(out, part.Text)
	}
	return strings.Join(out, "\n")
}

func tail(s string) string {
	if len(s) <= maxObservedOutput {
		return s
	}
	return "…" + strings.ToValidUTF8(s[len(s)-maxObservedOutput:], "")
}

// CommandStart reports a single foreground native shell invocation from its
// start event, without inferring a start from a result or rollout replay.
func CommandStart(event Event) (id, command string, ok bool) {
	event = DecodeEvent(event)
	if event.Type == "item.started" && event.item != nil && event.item.Type == "command_execution" {
		return event.item.ID, event.item.Command, event.item.ID != "" && event.item.Command != ""
	}
	if event.Type != "assistant" {
		return "", "", false
	}
	message := event.claudeMessage()
	if message == nil {
		return "", "", false
	}
	var tool *claudeBlock
	for i := range message.Blocks {
		block := &message.Blocks[i]
		if block.Type != "tool_use" {
			continue
		}
		if tool != nil {
			return "", "", false
		}
		tool = block
	}
	if tool == nil || tool.Name != "Bash" || tool.ID == "" {
		return "", "", false
	}
	var input struct {
		Command    string `json:"command"`
		Background bool   `json:"run_in_background"`
	}
	if err := json.Unmarshal(tool.Input, &input); err != nil || input.Background || input.Command == "" {
		return "", "", false
	}
	return tool.ID, input.Command, true
}
