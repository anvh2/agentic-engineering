package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash/fnv"
	"path/filepath"
	"strings"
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
	Reasoning  int64 // reasoning output tokens, when the provider reports them separately
	// Reconciled is false when a Codex update's own last counters differ from
	// what its total advanced by. Claude requests are always reconciled.
	Reconciled bool
	// OutputFinal says Output is the request's final count. A Claude stream
	// event carries the output counted so far, so a streamed count is a lower
	// bound until Claude Code's session transcript reports the final one
	// (request.final). A Codex usage record is final.
	OutputFinal bool
	SeenAt      time.Time
}

// ToolRecord is one native tool call and what its result looked like. Only the
// size and a digest of the result are kept, never its content.
type ToolRecord struct {
	ID                string
	Name              string
	RequestOrdinal    int
	Completed         bool
	IsError           bool
	ResultBytes       int64
	ResultSHA256      string
	Large             bool
	Latency           time.Duration // runtime clock between seeing the call and its result
	StartedPreviously bool          // its start was emitted before the live record was evicted
	StartObserved     bool          // the stream reported the start itself (Codex)
	calledAt          time.Time
}

// RequestLedger collects per-request and per-tool observations from a Claude
// stream. Codex exec exposes only turn totals, so its ledger stays empty and
// callers must report that as unavailable rather than as zero requests.
//
// Memory is bounded: only the request still growing and up to the pending-tool
// limit are held as records. Every native ID the turn has settled is remembered
// exactly (a 128-bit digest) up to nativeIDLimit per kind, so a late or
// repeated provider event is never counted twice within a turn. Past the limit
// IDs are no longer remembered, Dedup reports PARTIAL, and the trace store's
// keyed event UIDs remain the durable boundary.
type RequestLedger struct {
	now            func() time.Time
	order          []string
	requests       map[string]*RequestRecord
	tools          []*ToolRecord
	byTool         map[string]*ToolRecord
	ordinal        int
	previousPrompt int64
	seenRequests   idSet
	settledTools   idSet
	dormant        map[nativeKey]dormantTool
	partial        bool
	unassigned     int // Codex tools finished since the last request update
}

// nativeIDLimit bounds exact deduplication memory per turn and per kind. A turn
// rarely issues more than a few hundred requests (AEP-07 attempt 11: 61).
const nativeIDLimit = 1 << 16

// nativeKey is a 128-bit FNV-1a digest of a provider ID.
type nativeKey [16]byte

func keyOf(id string) nativeKey {
	h := fnv.New128a()
	_, _ = h.Write([]byte(id))
	var k nativeKey
	h.Sum(k[:0])
	return k
}

type idSet struct{ ids map[nativeKey]struct{} }

func (s *idSet) has(k nativeKey) bool { _, ok := s.ids[k]; return ok }

// add remembers k and reports false when the set is full.
func (s *idSet) add(k nativeKey) bool {
	if s.ids == nil {
		s.ids = map[nativeKey]struct{}{}
	}
	if _, ok := s.ids[k]; ok {
		return true
	}
	if len(s.ids) >= nativeIDLimit {
		return false
	}
	s.ids[k] = struct{}{}
	return true
}

// dormantTool keeps the call side of a pending tool whose live record was
// evicted, so a delayed result still correlates to its request.
type dormantTool struct {
	name     string
	ordinal  int
	calledAt time.Time
}

// Native ID deduplication coverage of a turn.
const (
	DedupExact   = "EXACT"
	DedupPartial = "PARTIAL"
)

func NewRequestLedger() *RequestLedger {
	return &RequestLedger{
		now:      time.Now,
		requests: map[string]*RequestRecord{},
		byTool:   map[string]*ToolRecord{},
		dormant:  map[nativeKey]dormantTool{},
	}
}

// Dedup reports whether every native ID of the turn was remembered.
func (l *RequestLedger) Dedup() string {
	if l.partial {
		return DedupPartial
	}
	return DedupExact
}

// LedgerSize is what a ledger currently holds, for bounded-memory checks.
type LedgerSize struct {
	LiveRequests, LiveTools, SeenRequests, SettledTools, DormantTools int
}

func (l *RequestLedger) Size() LedgerSize {
	return LedgerSize{
		LiveRequests: len(l.requests),
		LiveTools:    len(l.tools),
		SeenRequests: len(l.seenRequests.ids),
		SettledTools: len(l.settledTools.ids),
		DormantTools: len(l.dormant),
	}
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

// claudeSystem is a Claude stream-json "system" event: init names the model,
// compact_boundary reports a native compaction.
type claudeSystem struct {
	Subtype  string `json:"subtype"`
	Model    string `json:"model"`
	Metadata struct {
		Trigger   string `json:"trigger"`
		PreTokens *int64 `json:"pre_tokens"`
	} `json:"compact_metadata"`
}

// codexItem is the item of a Codex exec "item.completed" event, with the
// fields any observer reads.
type codexItem struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Server    string          `json:"server"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Result    json.RawMessage `json:"result"`
	Command   string          `json:"command"`
	ExitCode  *int            `json:"exit_code"`
	Status    string          `json:"status"`
	Text      string          `json:"text"`
	Output    string          `json:"aggregated_output"`
	Changes   []struct {
		Path string `json:"path"`
	} `json:"changes"`
}

// requestObserved is a Codex request.observed event: the usage one model
// response added, as the app-server's usage updates report it.
type requestObserved struct {
	ID         string `json:"id"`
	Ordinal    int    `json:"ordinal"`
	Model      string `json:"model"`
	Input      int64  `json:"input"` // includes cached tokens
	Cached     int64  `json:"cached"`
	CacheWrite int64  `json:"cache_write"`
	Output     int64  `json:"output"`
	Reasoning  int64  `json:"reasoning"`
	Reconciled bool   `json:"reconciled"`
	// ToolCalls is the response's own tool count when the source records it
	// (the Codex session record); nil means the tools that finished since the
	// previous update are this response's.
	ToolCalls *int `json:"tool_calls"`
}

// requestFinal is a request.final event: the final output count of a Claude
// main-thread request, read from Claude Code's session transcript once the
// request ended.
type requestFinal struct {
	ID     string `json:"id"`
	Output *int64 `json:"output"`
}

// EventRequestFinal is the synthetic event type carrying a request's final
// output count.
const EventRequestFinal = "request.final"

// DecodeEvent parses an event's payload once into the typed view its type
// needs and returns the event carrying it. Decoding an event again is free, so
// every consumer may call it; the stream callback calls it first so all of them
// share one decode. Events of other types keep only Raw.
func DecodeEvent(event Event) Event {
	if event.decoded {
		return event
	}
	event.decoded = true
	if event.Type == "" {
		var kind struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(event.Raw, &kind) == nil {
			event.Type = kind.Type
		}
	}
	switch event.Type {
	case "assistant", "user":
		var envelope struct {
			Message claudeMessage `json:"message"`
		}
		if json.Unmarshal(event.Raw, &envelope) == nil {
			_ = json.Unmarshal(envelope.Message.Content, &envelope.Message.Blocks)
			event.claude = &envelope.Message
		}
	case "system":
		var system claudeSystem
		if json.Unmarshal(event.Raw, &system) == nil {
			event.system = &system
		}
	case "item.completed", "item.started":
		var envelope struct {
			Item codexItem `json:"item"`
		}
		if json.Unmarshal(event.Raw, &envelope) == nil {
			event.item = &envelope.Item
		}
	case EventCommandReconciled:
		var command RolloutCommand
		if json.Unmarshal(event.Raw, &command) == nil {
			event.reconciled = &command
		}
	case "request.observed":
		var request requestObserved
		if json.Unmarshal(event.Raw, &request) == nil {
			event.request = &request
		}
	case EventRequestFinal:
		var final requestFinal
		if json.Unmarshal(event.Raw, &final) == nil {
			event.final = &final
		}
	}
	return event
}

func (event Event) claudeMessage() *claudeMessage { return DecodeEvent(event).claude }

// Observe reads one native event. Events that are not Claude assistant or
// tool-result messages are ignored.
func (l *RequestLedger) Observe(event Event) {
	event = DecodeEvent(event)
	switch event.Type {
	case "item.started", "item.completed":
		l.codexTool(event)
		return
	case "request.observed":
		l.codexRequest(event.request)
		return
	case EventRequestFinal:
		l.finalOutput(event.final)
		return
	}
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
		key := keyOf(b.ToolUseID)
		if l.settledTools.has(key) {
			continue // a repeated result of a tool already recorded
		}
		tool := l.byTool[b.ToolUseID]
		if tool == nil {
			if d, ok := l.dormant[key]; ok {
				delete(l.dormant, key)
				tool = &ToolRecord{
					ID:                b.ToolUseID,
					Name:              d.name,
					RequestOrdinal:    d.ordinal,
					StartedPreviously: true,
					calledAt:          d.calledAt,
				}
			} else {
				// Keep a native result without a known call as uncorrelated evidence.
				tool = &ToolRecord{ID: b.ToolUseID}
			}
			l.byTool[b.ToolUseID], l.tools = tool, append(l.tools, tool)
		}
		if tool.Completed {
			continue
		}
		sum := sha256.Sum256(b.Content)
		tool.Completed, tool.IsError = true, b.IsError
		tool.ResultBytes, tool.ResultSHA256 = int64(len(b.Content)), hex.EncodeToString(sum[:8])
		tool.Large = tool.ResultBytes > LargeToolResultBytes
		if !tool.calledAt.IsZero() {
			tool.Latency = l.now().Sub(tool.calledAt)
		}
	}
}

// CompactPending bounds unmatched tool calls after their starts have been
// emitted. An evicted call keeps only its name, request and call time, so a
// later result still correlates; past nativeIDLimit dormant calls even that is
// dropped and the turn's dedup coverage becomes PARTIAL.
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
			if len(l.dormant) < nativeIDLimit {
				l.dormant[keyOf(tool.ID)] = dormantTool{name: tool.Name, ordinal: tool.RequestOrdinal, calledAt: tool.calledAt}
			} else {
				l.partial = true
			}
			continue
		}
		remaining = append(remaining, tool)
	}
	clear(l.tools[len(remaining):])
	l.tools = remaining
	return evicted
}

func (l *RequestLedger) assistant(id, model string, usage streamUsage, blocks []claudeBlock) {
	if id == "" || l.seenRequests.has(keyOf(id)) {
		return // a late or repeated event of a request already recorded
	}
	r := l.requests[id]
	if r == nil {
		l.ordinal++
		r = &RequestRecord{Ordinal: l.ordinal, MessageID: id, SeenAt: l.now(), Reconciled: true}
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
		key := keyOf(b.ID)
		if _, dormant := l.dormant[key]; dormant || l.settledTools.has(key) {
			continue
		}
		l.byTool[b.ID] = &ToolRecord{ID: b.ID, Name: b.Name, RequestOrdinal: r.Ordinal, calledAt: l.now()}
		l.tools = append(l.tools, l.byTool[b.ID])
		r.ToolCalls++
	}
}

// codexToolName names a Codex tool item without its arguments: the MCP server
// and tool, or the command's program. Command arguments may carry paths or
// secrets and are never kept.
func codexToolName(item *codexItem) string {
	switch item.Type {
	case "mcp_tool_call":
		return "mcp:" + item.Server + "." + item.Tool
	case "command_execution":
		if fields := strings.Fields(item.Command); len(fields) > 0 {
			return "command:" + filepath.Base(fields[0])
		}
		return "command"
	case "file_change":
		return "file_change"
	}
	return ""
}

// codexTool records a Codex tool item. Codex reports a tool when it finishes
// and, when the app-server sends it, when it starts. The call belongs to the
// model response whose usage update arrives after it, which the ledger learns
// only then, so a tool carries no request ordinal (DERIVED later as a count on
// the request).
func (l *RequestLedger) codexTool(event Event) {
	item := event.item
	if item == nil || item.ID == "" || codexToolName(item) == "" {
		return
	}
	key := keyOf(item.ID)
	if l.settledTools.has(key) {
		return
	}
	tool := l.byTool[item.ID]
	if tool == nil {
		tool = &ToolRecord{ID: item.ID, Name: codexToolName(item)}
		l.byTool[item.ID], l.tools = tool, append(l.tools, tool)
	}
	if event.Type == "item.started" {
		if tool.calledAt.IsZero() {
			tool.calledAt, tool.StartObserved = l.now(), true
		}
		return
	}
	if tool.Completed {
		return
	}
	tool.Completed = true
	tool.IsError = item.Status == "failed" || item.ExitCode != nil && *item.ExitCode != 0
	tool.ResultBytes = int64(len(item.Output) + len(item.Result))
	sum := sha256.Sum256([]byte(item.Output + string(item.Result)))
	tool.ResultSHA256 = hex.EncodeToString(sum[:8])
	tool.Large = tool.ResultBytes > LargeToolResultBytes
	if !tool.calledAt.IsZero() {
		tool.Latency = l.now().Sub(tool.calledAt)
	}
	l.unassigned++
}

// codexRequest records one model response from its usage update. The tools
// that finished since the previous update are the ones that response asked for.
func (l *RequestLedger) codexRequest(r *requestObserved) {
	if r == nil || r.ID == "" || l.seenRequests.has(keyOf(r.ID)) || l.requests[r.ID] != nil {
		return
	}
	l.ordinal++
	record := &RequestRecord{
		Ordinal:     l.ordinal,
		MessageID:   r.ID,
		Model:       r.Model,
		SeenAt:      l.now(),
		CacheRead:   r.Cached,
		CacheWrite:  r.CacheWrite,
		Output:      r.Output,
		ToolCalls:   l.unassigned,
		Reasoning:   r.Reasoning,
		Reconciled:  r.Reconciled,
		OutputFinal: true,
	}
	if r.ToolCalls != nil {
		record.ToolCalls = *r.ToolCalls
	}
	record.Input = max(r.Input-r.Cached-r.CacheWrite, 0)
	l.unassigned = 0
	l.requests[r.ID], l.order = record, append(l.order, r.ID)
}

// finalOutput records a request's final output count. A request already
// emitted keeps the count it was emitted with, marked as streamed.
func (l *RequestLedger) finalOutput(f *requestFinal) {
	if f == nil || f.Output == nil || *f.Output < 0 {
		return
	}
	if r := l.requests[f.ID]; r != nil {
		r.Output, r.OutputFinal = max(r.Output, *f.Output), true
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
// native updates; settled IDs are remembered so a replay is not counted again.
func (l *RequestLedger) Compact(requests int, settledTools []string) {
	requests = min(requests, len(l.order))
	if requests > 0 {
		final := l.requests[l.order[requests-1]]
		l.previousPrompt = final.Input + final.CacheRead + final.CacheWrite
		for _, id := range l.order[:requests] {
			delete(l.requests, id)
			if !l.seenRequests.add(keyOf(id)) {
				l.partial = true
			}
		}
		l.order = append(l.order[:0:0], l.order[requests:]...)
	}
	if len(settledTools) == 0 {
		return
	}
	settled := make(map[string]bool, len(settledTools))
	for _, id := range settledTools {
		settled[id] = true
		delete(l.byTool, id)
		if !l.settledTools.add(keyOf(id)) {
			l.partial = true
		}
	}
	remaining := l.tools[:0]
	for _, tool := range l.tools {
		if !settled[tool.ID] {
			remaining = append(remaining, tool)
		}
	}
	clear(l.tools[len(remaining):])
	l.tools = remaining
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
