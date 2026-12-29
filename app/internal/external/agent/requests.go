package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash/fnv"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	CacheHit         = "HIT"
	CacheBreakPart   = "BREAK_PARTIAL"
	CacheBreakFull   = "BREAK_FULL"
	CacheColdStart   = "COLD_START"
	CacheWarmStart   = "WARM_START"
	cacheHitFraction = 90
)

const LargeToolResultBytes = 16 * 1024

type RequestRecord struct {
	Ordinal     int
	MessageID   string
	Model       string
	Input       int64
	CacheRead   int64
	CacheWrite  int64
	Output      int64
	Prompt      int64
	Growth      int64
	CacheState  string
	ToolCalls   int
	Reasoning   int64
	Reconciled  bool
	OutputFinal bool
	SeenAt      time.Time
}

type ToolRecord struct {
	ID                string
	Name              string
	RequestOrdinal    int
	Completed         bool
	IsError           bool
	ResultBytes       int64
	ResultSHA256      string
	Large             bool
	Latency           time.Duration
	StartedPreviously bool
	StartObserved     bool
	// CalledAt is when the runtime first saw the call. Without an observed
	// start it is the time of the result, and Latency is unknown.
	CalledAt time.Time
	// Repository is the antra repo operation a shell command ran, such as
	// "map" or "nav.references"; empty for every other tool. The command
	// itself is never kept.
	Repository string
}

// Timed says whether Latency was measured.
func (t ToolRecord) Timed() bool { return t.RequestOrdinal > 0 || t.StartObserved }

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
	unassigned     int
}

const nativeIDLimit = 1 << 16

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

type dormantTool struct {
	name       string
	repository string
	ordinal    int
	calledAt   time.Time
}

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

func (l *RequestLedger) Dedup() string {
	if l.partial {
		return DedupPartial
	}
	return DedupExact
}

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

type claudeSystem struct {
	Subtype  string `json:"subtype"`
	Model    string `json:"model"`
	Metadata struct {
		Trigger   string `json:"trigger"`
		PreTokens *int64 `json:"pre_tokens"`
	} `json:"compact_metadata"`
}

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

type requestObserved struct {
	ID         string `json:"id"`
	Ordinal    int    `json:"ordinal"`
	Model      string `json:"model"`
	Input      int64  `json:"input"`
	Cached     int64  `json:"cached"`
	CacheWrite int64  `json:"cache_write"`
	Output     int64  `json:"output"`
	Reasoning  int64  `json:"reasoning"`
	Reconciled bool   `json:"reconciled"`
	ToolCalls  *int   `json:"tool_calls"`
}

type requestFinal struct {
	ID     string `json:"id"`
	Output *int64 `json:"output"`
}

const EventRequestFinal = "request.final"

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
			continue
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
					CalledAt:          d.calledAt,
					Repository:        d.repository,
				}
			} else {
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
		if !tool.CalledAt.IsZero() {
			tool.Latency = l.now().Sub(tool.CalledAt)
		}
	}
}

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
				l.dormant[keyOf(tool.ID)] = dormantTool{
					name:       tool.Name,
					repository: tool.Repository,
					ordinal:    tool.RequestOrdinal,
					calledAt:   tool.CalledAt,
				}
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
		return
	}
	r := l.requests[id]
	if r == nil {
		l.ordinal++
		r = &RequestRecord{Ordinal: l.ordinal, MessageID: id, SeenAt: l.now(), Reconciled: true}
		l.requests[id], l.order = r, append(l.order, id)
	}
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
		l.byTool[b.ID] = &ToolRecord{
			ID:             b.ID,
			Name:           b.Name,
			RequestOrdinal: r.Ordinal,
			CalledAt:       l.now(),
			Repository:     claudeRepositoryOperation(b),
		}
		l.tools = append(l.tools, l.byTool[b.ID])
		r.ToolCalls++
	}
}

// repositoryCommand finds a call of antra repo where a shell runs a command:
// at the start, after an operator, or as the script of sh -c.
var repositoryCommand = regexp.MustCompile(`(?:^|[;&|(\n]|\s-l?c\s+['"]?)\s*(?:\S*/)?antra\s+repo\s+(map|nav\s+(?:definition|references|implementations|symbols))(?:$|[\s'";&|)])`)

// repositoryOperation names the antra repo operation of a shell command, or
// returns "".
func repositoryOperation(command string) string {
	match := repositoryCommand.FindStringSubmatch(command)
	if match == nil {
		return ""
	}
	return strings.Join(strings.Fields(match[1]), ".")
}

func claudeRepositoryOperation(b claudeBlock) string {
	if b.Name != "Bash" {
		return ""
	}
	var input struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(b.Input, &input); err != nil {
		return ""
	}
	return repositoryOperation(input.Command)
}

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
		tool = &ToolRecord{ID: item.ID, Name: codexToolName(item), Repository: repositoryOperation(item.Command)}
		l.byTool[item.ID], l.tools = tool, append(l.tools, tool)
	}
	if event.Type == "item.started" {
		if tool.CalledAt.IsZero() {
			tool.CalledAt, tool.StartObserved = l.now(), true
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
	if tool.CalledAt.IsZero() {
		tool.CalledAt = l.now()
	} else {
		tool.Latency = l.now().Sub(tool.CalledAt)
	}
	l.unassigned++
}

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

func (l *RequestLedger) Tools() []ToolRecord {
	out := make([]ToolRecord, 0, len(l.tools))
	for _, t := range l.tools {
		out = append(out, *t)
	}
	return out
}
