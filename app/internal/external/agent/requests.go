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
	now      func() time.Time
	order    []string
	requests map[string]*RequestRecord
	tools    []*ToolRecord
	byTool   map[string]*ToolRecord
}

func NewRequestLedger() *RequestLedger {
	return &RequestLedger{now: time.Now, requests: map[string]*RequestRecord{}, byTool: map[string]*ToolRecord{}}
}

type streamUsage struct {
	Input      int64 `json:"input_tokens"`
	CacheRead  int64 `json:"cache_read_input_tokens"`
	CacheWrite int64 `json:"cache_creation_input_tokens"`
	Output     int64 `json:"output_tokens"`
}

// Observe reads one native event. Events that are not Claude assistant or
// tool-result messages are ignored.
func (l *RequestLedger) Observe(event Event) {
	if event.Type != "assistant" && event.Type != "user" {
		return
	}
	var e struct {
		Message struct {
			ID      string          `json:"id"`
			Model   string          `json:"model"`
			Usage   streamUsage     `json:"usage"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(event.Raw, &e) != nil {
		return
	}
	var blocks []struct {
		Type    string          `json:"type"`
		ID      string          `json:"id"`
		Name    string          `json:"name"`
		UseID   string          `json:"tool_use_id"`
		IsError bool            `json:"is_error"`
		Content json.RawMessage `json:"content"`
	}
	_ = json.Unmarshal(e.Message.Content, &blocks) // string content carries no blocks
	if event.Type == "assistant" {
		l.assistant(e.Message.ID, e.Message.Model, e.Message.Usage, blocks)
		return
	}
	for _, b := range blocks {
		if b.Type != "tool_result" {
			continue
		}
		tool := l.byTool[b.UseID]
		if tool == nil || tool.Completed {
			continue
		}
		sum := sha256.Sum256(b.Content)
		tool.Completed, tool.IsError = true, b.IsError
		tool.ResultBytes, tool.ResultSHA256 = int64(len(b.Content)), hex.EncodeToString(sum[:8])
		tool.Large = tool.ResultBytes > LargeToolResultBytes
		tool.Latency = l.now().Sub(tool.calledAt)
	}
}

func (l *RequestLedger) assistant(id, model string, usage streamUsage, blocks []struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	UseID   string          `json:"tool_use_id"`
	IsError bool            `json:"is_error"`
	Content json.RawMessage `json:"content"`
}) {
	if id == "" {
		return
	}
	r := l.requests[id]
	if r == nil {
		r = &RequestRecord{Ordinal: len(l.order) + 1, MessageID: id, SeenAt: l.now()}
		l.requests[id], l.order = r, append(l.order, id)
	}
	// One message arrives as several events with growing output counts; the
	// largest value of each counter is the message's final usage.
	r.Model = firstNonEmpty(model, r.Model)
	r.Input, r.CacheRead = max(r.Input, usage.Input), max(r.CacheRead, usage.CacheRead)
	r.CacheWrite, r.Output = max(r.CacheWrite, usage.CacheWrite), max(r.Output, usage.Output)
	for _, b := range blocks {
		if b.Type != "tool_use" || b.ID == "" || l.byTool[b.ID] != nil {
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
	var previous int64
	for i, id := range l.order {
		r := *l.requests[id]
		r.Prompt = r.Input + r.CacheRead + r.CacheWrite
		if i > 0 {
			r.Growth = r.Prompt - previous
		}
		r.CacheState = cacheState(i == 0, r, previous)
		previous = r.Prompt
		out = append(out, r)
	}
	return out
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
