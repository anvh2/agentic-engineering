package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// Cache states of one model request, derived by comparing its cached-read
// tokens with the prompt the previous request of the same turn sent. They
// classify a measurement; they never assert why a cache was missed.
const (
	CacheHit         = "HIT"           // at least 90% of the previous prompt was read from cache
	CacheBreakPart   = "BREAK_PARTIAL" // some, but under 90%, of the previous prompt was read
	CacheBreakFull   = "BREAK_FULL"    // nothing was read although the previous prompt was cached
	CacheColdStart   = "COLD_START"    // first request of a turn that read nothing from cache
	CacheWarmStart   = "WARM_START"    // first request of a turn that read part or all of its prompt
	cacheHitFraction = 90
)

// LargeToolResultBytes is the serialized size above which one tool result is
// flagged as large, the evidence for filter-first tool guidance.
const LargeToolResultBytes = 16 * 1024

// RequestRecord is one native model request, identified by the provider's
// message id and reported by the native stream (OBSERVED). Token counts come
// from that message's own usage; the cache state is DERIVED.
type RequestRecord struct {
	Ordinal    int
	MessageID  string
	Model      string
	Input      int64 // uncached input
	CacheRead  int64
	CacheWrite int64
	Output     int64
	Prompt     int64 // Input + CacheRead + CacheWrite
	Growth     int64 // Prompt minus the previous request's prompt; zero for the first
	CacheState string
	ToolCalls  int
	SeenAt     time.Time
}

// ToolRecord is one native tool call and what its result looked like. Only the
// size and a digest of the result are kept, never its content.
type ToolRecord struct {
	ID             string
	Name           string
	RequestOrdinal int
	Completed      bool
	IsError        bool
	ResultBytes    int64
	ResultSHA256   string
	Large          bool
	Latency        time.Duration // runtime clock between seeing the call and its result
	calledAt       time.Time
}

// RequestLedger collects per-request and per-tool observations from a Claude
// stream. Codex exec exposes only turn totals, so its ledger stays empty and
// callers must report that as unavailable rather than as zero requests.
type RequestLedger struct {
	now                 func() time.Time
	order               []string
	requests            map[string]*RequestRecord
	tools               []*ToolRecord
	byTool              map[string]*ToolRecord
	ordinal             int
	previousPrompt      int64
	retired             map[string]bool
	retiredOrder        []string
	retiredRequests     map[string]bool
	retiredRequestOrder []string
}

func NewRequestLedger() *RequestLedger {
	return &RequestLedger{now: time.Now, requests: map[string]*RequestRecord{}, byTool: map[string]*ToolRecord{}, retired: map[string]bool{}, retiredRequests: map[string]bool{}}
}

type streamUsage struct {
	Input      int64 `json:"input_tokens"`
	CacheRead  int64 `json:"cache_read_input_tokens"`
	CacheWrite int64 `json:"cache_creation_input_tokens"`
	Output     int64 `json:"output_tokens"`
}

type claudeMessage struct {
	ID      string          `json:"id"`
	Model   string          `json:"model"`
	Usage   streamUsage     `json:"usage"`
	Content json.RawMessage `json:"content"`
	Blocks  []claudeBlock   `json:"-"`
}

// DecodeClaudeEvent shares one normalized message across stream consumers.
func DecodeClaudeEvent(event Event) Event {
	if event.claude != nil {
		return event
	}
	if event.Type == "" {
		var kind struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(event.Raw, &kind) == nil {
			event.Type = kind.Type
		}
	}
	if event.Type != "assistant" && event.Type != "user" {
		return event
	}
	var envelope struct {
		Message claudeMessage `json:"message"`
	}
	if json.Unmarshal(event.Raw, &envelope) != nil {
		return event
	}
	_ = json.Unmarshal(envelope.Message.Content, &envelope.Message.Blocks)
	event.claude = &envelope.Message
	return event
}

func (event Event) claudeMessage() *claudeMessage {
	if event.claude != nil {
		return event.claude
	}
	return DecodeClaudeEvent(event).claude
}

// Observe reads one native event. Events that are not Claude assistant or
// tool-result messages are ignored.
func (l *RequestLedger) Observe(event Event) {
	event = DecodeClaudeEvent(event)
	if event.Type != "assistant" && event.Type != "user" {
		return
	}
	message := event.claudeMessage()
	if message == nil {
		return
	}
	if event.Type == "assistant" {
		l.assistant(message.ID, message.Model, message.Usage, message.Blocks)
		return
	}
	for _, b := range message.Blocks {
		if b.Type != "tool_result" || b.ToolUseID == "" {
			continue
		}
		tool := l.byTool[b.ToolUseID]
		if l.retired[b.ToolUseID] {
			continue
		}
		if tool == nil {
			// Keep a native result without a known call as uncorrelated evidence.
			tool = &ToolRecord{ID: b.ToolUseID}
			l.byTool[b.ToolUseID], l.tools = tool, append(l.tools, tool)
		}
		if tool.Completed {
			continue
		}
		sum := sha256.Sum256(b.Content)
		tool.Completed, tool.IsError = true, b.IsError
		tool.ResultBytes, tool.ResultSHA256 = int64(len(b.Content)), hex.EncodeToString(sum[:8])
		tool.Large = tool.ResultBytes > LargeToolResultBytes
		tool.Latency = l.now().Sub(tool.calledAt)
	}
}

// CompactPending bounds unmatched tool calls after their starts have been
// emitted. A later result remains observable but its call details are unknown.
func (l *RequestLedger) CompactPending(limit int) []string {
	if limit < 0 || len(l.tools) <= limit {
		return nil
	}
	var evicted []string
	remaining := l.tools[:0]
	for _, tool := range l.tools {
		if len(l.tools)-len(evicted) > limit && !tool.Completed {
			evicted = append(evicted, tool.ID)
			delete(l.byTool, tool.ID)
			continue
		}
		remaining = append(remaining, tool)
	}
	l.tools = remaining
	return evicted
}

func (l *RequestLedger) assistant(id, model string, usage streamUsage, blocks []claudeBlock) {
	if id == "" {
		return
	}
	if l.retiredRequests[id] {
		return
	}
	r := l.requests[id]
	if r == nil {
		l.ordinal++
		r = &RequestRecord{Ordinal: l.ordinal, MessageID: id, SeenAt: l.now()}
		l.requests[id], l.order = r, append(l.order, id)
	}
	// One message arrives as several events with growing output counts; the
	// largest value of each counter is the message's final usage.
	r.Model = firstNonEmpty(model, r.Model)
	r.Input, r.CacheRead = max(r.Input, usage.Input), max(r.CacheRead, usage.CacheRead)
	r.CacheWrite, r.Output = max(r.CacheWrite, usage.CacheWrite), max(r.Output, usage.Output)
	for _, b := range blocks {
		if b.Type != "tool_use" || b.ID == "" || l.byTool[b.ID] != nil || l.retired[b.ID] {
			continue
		}
		tool := &ToolRecord{ID: b.ID, Name: b.Name, RequestOrdinal: r.Ordinal, calledAt: l.now()}
		l.byTool[b.ID], l.tools = tool, append(l.tools, tool)
		r.ToolCalls++
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// Requests returns the requests in the order the provider sent them, with
// their derived prompt size, growth and cache state.
func (l *RequestLedger) Requests() []RequestRecord {
	out := make([]RequestRecord, 0, len(l.order))
	previous := l.previousPrompt
	for _, id := range l.order {
		r := *l.requests[id]
		r.Prompt = r.Input + r.CacheRead + r.CacheWrite
		if r.Ordinal > 1 {
			r.Growth = r.Prompt - previous
		}
		r.CacheState = cacheState(r.Ordinal == 1, r, previous)
		previous = r.Prompt
		out = append(out, r)
	}
	return out
}

// Compact discards records only after the caller has submitted their trace
// events. The current request and unsettled tools remain available for later
// native updates. Historical observations live in the trace store.
func (l *RequestLedger) Compact(requests int, settledTools []string) {
	if requests > len(l.order) {
		requests = len(l.order)
	}
	if requests > 0 {
		final := l.requests[l.order[requests-1]]
		l.previousPrompt = final.Input + final.CacheRead + final.CacheWrite
		for _, id := range l.order[:requests] {
			delete(l.requests, id)
			l.retiredRequests[id] = true
			l.retiredRequestOrder = append(l.retiredRequestOrder, id)
		}
		l.order = l.order[requests:]
		const recentRequestIDs = 512
		for len(l.retiredRequestOrder) > recentRequestIDs {
			delete(l.retiredRequests, l.retiredRequestOrder[0])
			l.retiredRequestOrder = l.retiredRequestOrder[1:]
		}
	}
	if len(settledTools) == 0 {
		return
	}
	settled := make(map[string]bool, len(settledTools))
	for _, id := range settledTools {
		settled[id] = true
		delete(l.byTool, id)
		l.retired[id] = true
		l.retiredOrder = append(l.retiredOrder, id)
	}
	remaining := l.tools[:0]
	for _, tool := range l.tools {
		if !settled[tool.ID] {
			remaining = append(remaining, tool)
		}
	}
	l.tools = remaining
	const recentToolIDs = 512
	for len(l.retiredOrder) > recentToolIDs {
		delete(l.retired, l.retiredOrder[0])
		l.retiredOrder = l.retiredOrder[1:]
	}
}

func cacheState(first bool, r RequestRecord, previousPrompt int64) string {
	if first {
		if r.CacheRead == 0 {
			return CacheColdStart
		}
		return CacheWarmStart
	}
	switch {
	case previousPrompt > 0 && r.CacheRead*100 >= previousPrompt*cacheHitFraction:
		return CacheHit
	case r.CacheRead == 0:
		return CacheBreakFull
	default:
		return CacheBreakPart
	}
}

// Tools returns the observed tool calls in call order.
func (l *RequestLedger) Tools() []ToolRecord {
	out := make([]ToolRecord, 0, len(l.tools))
	for _, t := range l.tools {
		out = append(out, *t)
	}
	return out
}
