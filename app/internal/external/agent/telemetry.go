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
//
// Its native-ID bookkeeping is bounded: IDs are kept as fixed-size digests up to
// nativeIDLimit per set, and a Read call's path is held only until its result
// arrives. A turn that exceeds a bound keeps counting, and Dedup reports
// PARTIAL so the counts are not presented as exact.
type ContextMeter struct {
	Metrics   ContextMetrics
	requests  idSet
	nRequests int
	calls     idSet
	results   idSet
	mcp       idSet
	pending   map[nativeKey][]string // Read or Bash tool_use ID -> files it reads, until its result
	partial   bool
	reads     map[string]int
	knowledge map[string]string
}

// seen reports whether id is already in set and remembers it otherwise. A full
// set cannot answer, so the ID counts as new and the meter becomes PARTIAL.
func (m *ContextMeter) seen(set *idSet, id string) bool {
	k := keyOf(id)
	if set.has(k) {
		return true
	}
	if !set.add(k) {
		m.partial = true
	}
	return false
}

// Dedup reports whether every native ID of the turn was deduplicated exactly.
func (m *ContextMeter) Dedup() string {
	if m.partial {
		return DedupPartial
	}
	return DedupExact
}

func NewContextMeter(index string) *ContextMeter {
	m := &ContextMeter{
		pending:   map[nativeKey][]string{},
		reads:     map[string]int{},
		knowledge: map[string]string{},
	}
	for _, line := range strings.Split(index, "\n") {
		parts := strings.Split(line, " | ")
		if len(parts) >= 5 {
			m.knowledge[strings.TrimSpace(parts[len(parts)-1])] = strings.TrimPrefix(parts[0], "- ")
		}
	}
	return m
}

func (m *ContextMeter) Observe(event Event) {
	event = DecodeEvent(event)
	if event.Type == "request.observed" && event.request != nil && event.request.ID != "" && !m.seen(&m.requests, event.request.ID) {
		m.nRequests++
		n := m.nRequests
		m.Metrics.NativeRequests = &n
	}
	message := event.claude
	if event.Type == "assistant" && message != nil {
		if message.ID != "" && !m.seen(&m.requests, message.ID) {
			m.nRequests++
			n := m.nRequests
			m.Metrics.NativeRequests = &n
		}
		for _, b := range message.Blocks {
			if b.Type != "tool_use" || b.ID == "" || m.seen(&m.calls, b.ID) {
				continue
			}
			m.Metrics.NativeToolCalls++
			if strings.HasPrefix(b.Name, "mcp__"+MCPServerName+"__") {
				m.seen(&m.mcp, b.ID)
				m.Metrics.MCPRequestBytes += len(b.Input)
			}
			var in struct {
				FilePath string `json:"file_path"`
				Command  string `json:"command"`
			}
			if json.Unmarshal(b.Input, &in) != nil {
				continue
			}
			var paths []string
			switch b.Name {
			case "Read":
				if in.FilePath != "" {
					paths = []string{in.FilePath}
				}
			case "Bash":
				paths = shellReadPaths(in.Command)
			}
			if len(paths) == 0 {
				continue
			}
			if len(m.pending) < nativeIDLimit {
				m.pending[keyOf(b.ID)] = paths
			} else {
				m.partial = true
			}
		}
	}
	if event.Type == "user" && message != nil {
		for _, b := range message.Blocks {
			if b.Type != "tool_result" || b.ToolUseID == "" || m.seen(&m.results, b.ToolUseID) {
				continue
			}
			k := keyOf(b.ToolUseID)
			if m.mcp.has(k) {
				m.Metrics.MCPResponseBytes += len(b.Content)
			}
			if paths, ok := m.pending[k]; ok {
				delete(m.pending, k)
				if !b.IsError {
					for _, path := range paths {
						m.read(path)
					}
				}
			}
		}
	}
	if item := event.item; event.Type == "item.completed" && item != nil && item.ID != "" && !m.seen(&m.calls, item.ID) {
		switch item.Type {
		case "mcp_tool_call":
			m.Metrics.NativeToolCalls++
			if item.Server == MCPServerName {
				m.Metrics.MCPRequestBytes += len(item.Arguments)
				m.Metrics.MCPResponseBytes += len(item.Result)
			}
		case "command_execution", "file_change":
			m.Metrics.NativeToolCalls++
		}
		if item.Type == "command_execution" && item.ExitCode != nil && *item.ExitCode == 0 {
			for _, path := range shellReadPaths(item.Command) {
				m.read(path)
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
