package agent

import (
	"encoding/json"
	"strings"
)

// ContextMetrics contains measurements, never prompts, commands or tool outputs.
// Request count is unknown when the native stream does not expose request IDs.
type ContextMetrics struct {
	RoleBytes              int  `json:"roleBytes"`
	KnowledgeBytes         int  `json:"knowledgeBytes"`
	IndexBytes             int  `json:"indexBytes"`
	ConfigurationBytes     int  `json:"configurationBytes"`
	SelectedDocuments      int  `json:"selectedDocuments"`
	AvailableDocuments     int  `json:"availableDocuments"`
	InjectedDocuments      int  `json:"injectedDocuments"`
	BootstrapBytes         int  `json:"bootstrapBytes"`
	InjectedBootstrapBytes int  `json:"injectedBootstrapBytes"`
	PhasePromptBytes       int  `json:"phasePromptBytes"`
	Resumed                bool `json:"resumed"`
	NativeRequests         *int `json:"nativeRequests"`
	NativeToolCalls        int  `json:"nativeToolCalls"`
	MCPRequestBytes        int  `json:"mcpRequestBytes"`
	MCPResponseBytes       int  `json:"mcpResponseBytes"`
	KnowledgeReads         int  `json:"knowledgeReads"`
	RepeatedKnowledgeReads int  `json:"repeatedKnowledgeReads"`
}

// ContextMeter measures serialized native event payloads; these byte counts are
// not provider token counts or the harness's model-visible representation.
type ContextMeter struct {
	Metrics   ContextMetrics
	requests  map[string]bool
	calls     map[string]bool
	results   map[string]bool
	mcp       map[string]bool
	reads     map[string]int
	knowledge map[string]string
}

func NewContextMeter(index string) *ContextMeter {
	m := &ContextMeter{requests: map[string]bool{}, calls: map[string]bool{}, results: map[string]bool{}, mcp: map[string]bool{}, reads: map[string]int{}, knowledge: map[string]string{}}
	for _, line := range strings.Split(index, "\n") {
		parts := strings.Split(line, " | ")
		if len(parts) >= 5 {
			m.knowledge[strings.TrimSpace(parts[len(parts)-1])] = strings.TrimPrefix(parts[0], "- ")
		}
	}
	return m
}

func (m *ContextMeter) Observe(event Event) {
	event = DecodeClaudeEvent(event)
	var e struct {
		Type    string `json:"type"`
		Message struct {
			ID      string          `json:"id"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		Item struct {
			ID        string          `json:"id"`
			Type      string          `json:"type"`
			Server    string          `json:"server"`
			Arguments json.RawMessage `json:"arguments"`
			Result    json.RawMessage `json:"result"`
			Command   string          `json:"command"`
			ExitCode  *int            `json:"exit_code"`
		} `json:"item"`
	}
	if event.Type == "assistant" || event.Type == "user" {
		message := event.claudeMessage()
		if message == nil {
			return
		}
		e.Type, e.Message.ID = event.Type, message.ID
	} else if json.Unmarshal(event.Raw, &e) != nil {
		return
	}
	if e.Type == "assistant" {
		if e.Message.ID != "" && !m.requests[e.Message.ID] {
			m.requests[e.Message.ID] = true
			n := len(m.requests)
			m.Metrics.NativeRequests = &n
		}
		for _, b := range event.claudeMessage().Blocks {
			if b.Type != "tool_use" || b.ID == "" || m.calls[b.ID] {
				continue
			}
			m.calls[b.ID] = true
			m.Metrics.NativeToolCalls++
			if strings.HasPrefix(b.Name, "mcp__"+MCPServerName+"__") {
				m.mcp[b.ID] = true
				m.Metrics.MCPRequestBytes += len(b.Input)
			}
			var in struct {
				FilePath string `json:"file_path"`
			}
			if b.Name == "Read" && json.Unmarshal(b.Input, &in) == nil {
				m.calls["read:"+b.ID+":"+in.FilePath] = true
			}
		}
	}
	if e.Type == "user" {
		for _, b := range event.claudeMessage().Blocks {
			if b.Type != "tool_result" || b.ToolUseID == "" || m.results[b.ToolUseID] {
				continue
			}
			m.results[b.ToolUseID] = true
			if m.mcp[b.ToolUseID] {
				m.Metrics.MCPResponseBytes += len(b.Content)
			}
			if !b.IsError {
				for key := range m.calls {
					if strings.HasPrefix(key, "read:"+b.ToolUseID+":") {
						m.read(strings.TrimPrefix(key, "read:"+b.ToolUseID+":"))
					}
				}
			}
		}
	}
	if e.Type == "item.completed" && e.Item.ID != "" && !m.calls[e.Item.ID] {
		m.calls[e.Item.ID] = true
		switch e.Item.Type {
		case "mcp_tool_call":
			m.Metrics.NativeToolCalls++
			if e.Item.Server == MCPServerName {
				m.Metrics.MCPRequestBytes += len(e.Item.Arguments)
				m.Metrics.MCPResponseBytes += len(e.Item.Result)
			}
		case "command_execution", "file_change":
			m.Metrics.NativeToolCalls++
		}
		if e.Item.Type == "command_execution" && e.Item.ExitCode != nil && *e.Item.ExitCode == 0 {
			// Conservative observation: only explicit cat reads, not arbitrary mentions.
			command := strings.Trim(strings.TrimPrefix(e.Item.Command, "/bin/zsh -lc "), "'\"")
			if strings.HasPrefix(command, "cat ") && !strings.ContainsAny(command, ";|&><\n") {
				for _, path := range strings.Fields(strings.TrimPrefix(command, "cat ")) {
					m.read(strings.Trim(path, "'\""))
				}
			}
		}
	}
}

func (m *ContextMeter) read(path string) {
	for relative, id := range m.knowledge {
		if path != relative && !strings.HasSuffix(path, "/"+relative) {
			continue
		}
		m.Metrics.KnowledgeReads++
		if m.reads[id] > 0 {
			m.Metrics.RepeatedKnowledgeReads++
		}
		m.reads[id]++
	}
}

// Reads returns how often each knowledge document was observably read.
func (m *ContextMeter) Reads() map[string]int {
	out := make(map[string]int, len(m.reads))
	for id, n := range m.reads {
		out[id] = n
	}
	return out
}
