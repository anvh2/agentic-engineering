package agent

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// ObservationKind classifies an action read from a native event stream.
type ObservationKind string

const (
	ObservedText          ObservationKind = "text"
	ObservedCommand       ObservationKind = "command"
	ObservedEdit          ObservationKind = "edit"
	ObservedCollaboration ObservationKind = "collaboration"
	// ObservedDenied is a call the native permission system or a hook refused;
	// nothing ran.
	ObservedDenied ObservationKind = "denied"
)

// Observation is one completed native action. It comes from the harness's own
// events, never from what the model says it did.
type Observation struct {
	Kind    ObservationKind
	Tool    string
	Command string
	Paths   []string
	// ExitCode is nil when the harness did not report one.
	ExitCode *int
	Failed   bool
	// Succeeded means the harness reported a finished command without failure.
	// Claude Code reports no exit code for a successful command, so success is
	// recorded separately instead of inventing one.
	Succeeded bool
	// Background marks a command whose completion was not observed.
	Background bool
	Output     string // bounded tail
	// Source says where the action came from: CommandSourceStream for a native
	// stream event, CommandSourceRollout for a command recovered from Codex's own
	// session record. Empty means the native stream.
	Source string
	// BatchCall, BatchIndex and BatchSize locate a command inside a Codex
	// code-mode call that ran several commands. BatchSize is 0 outside a batch.
	BatchCall  string
	BatchIndex int
	BatchSize  int
	// CommandUnknown is true for a recovered result whose command text could not
	// be read from a dynamic script; Command then carries an explicit marker.
	CommandUnknown bool
}

const maxObservedOutput = 2 << 10

// Observer pairs native start and result events. Use one per turn.
type Observer struct {
	kind    Kind
	pending map[string]Observation
}

// NewObserver returns an Observer for one turn of the given harness.
func NewObserver(kind Kind) *Observer {
	return &Observer{kind: kind, pending: map[string]Observation{}}
}

// Observe returns the actions this event completes.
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
	if event.Type != "item.completed" || event.item == nil {
		return nil
	}
	item := event.item
	if item.Type == "agent_message" && strings.TrimSpace(item.Text) != "" {
		return []Observation{{Kind: ObservedText, Output: tail(item.Text)}}
	}
	failed := item.Status == "failed"
	if item.Type == "command_execution" {
		if item.Status == "declined" {
			return []Observation{{Kind: ObservedDenied, Tool: "shell", Command: item.Command, Failed: true}}
		}
		failed = failed || (item.ExitCode != nil && *item.ExitCode != 0)
		return []Observation{{
			Kind:      ObservedCommand,
			Tool:      "shell",
			Command:   item.Command,
			ExitCode:  item.ExitCode,
			Failed:    failed,
			Succeeded: !failed && item.ExitCode != nil,
			Output:    tail(item.Output),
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

// reconciledObservation maps a command recovered from the Codex rollout. It is
// a command like any other for gates and evidence, and it keeps its source.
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
		out = append(out, claudeFinish(observed, block))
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

// claudeRefusals are the leading texts of results for calls that never ran.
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
