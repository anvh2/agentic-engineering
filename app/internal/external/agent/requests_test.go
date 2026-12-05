package agent

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

func assistantEvent(id string, in, read, write, out int64, tools ...string) Event {
	var blocks []map[string]any
	for _, tool := range tools {
		blocks = append(blocks, map[string]any{"type": "tool_use", "id": "tu_" + tool, "name": tool, "input": map[string]any{}})
	}
	raw, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{
		"id": id, "model": "claude-haiku-4-5-20251001", "content": blocks,
		"usage": map[string]int64{"input_tokens": in, "cache_read_input_tokens": read, "cache_creation_input_tokens": write, "output_tokens": out},
	}})
	return Event{Type: "assistant", Raw: raw}
}

func resultEvent(toolUseID string, content string, isError bool) Event {
	raw, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"content": []map[string]any{
		{"type": "tool_result", "tool_use_id": toolUseID, "is_error": isError, "content": content},
	}}})
	return Event{Type: "user", Raw: raw}
}

func TestRequestLedgerClassifiesCacheStatePerRequest(t *testing.T) {
	l := NewRequestLedger()
	l.Observe(assistantEvent("m1", 5, 0, 94000, 10))     // resumed turn: nothing read, whole prompt rewritten
	l.Observe(assistantEvent("m1", 5, 0, 94000, 40))     // the same message again with more output
	l.Observe(assistantEvent("m2", 5, 94000, 300, 20))   // reads the previous prompt
	l.Observe(assistantEvent("m3", 5, 40000, 54000, 20)) // partial break
	l.Observe(assistantEvent("m4", 5, 0, 94300, 20))     // full break
	got := l.Requests()
	if len(got) != 4 {
		t.Fatalf("one request per message id, got %d", len(got))
	}
	want := []struct {
		state  string
		prompt int64
		growth int64
		output int64
	}{
		{CacheColdStart, 94005, 0, 40},
		{CacheHit, 94305, 300, 20},
		{CacheBreakPart, 94005, -300, 20},
		{CacheBreakFull, 94305, 300, 20},
	}
	for i, w := range want {
		if got[i].CacheState != w.state || got[i].Prompt != w.prompt || got[i].Growth != w.growth || got[i].Output != w.output {
			t.Errorf("request %d = %+v, want %+v", i+1, got[i], w)
		}
	}
	if got[0].Ordinal != 1 || got[3].Ordinal != 4 {
		t.Fatalf("ordinals must follow arrival order: %+v", got)
	}
}

func TestRequestLedgerCorrelatesToolCallsWithTheirResults(t *testing.T) {
	l := NewRequestLedger()
	clock := time.Unix(100, 0)
	l.now = func() time.Time { return clock }
	l.Observe(assistantEvent("m1", 1, 0, 100, 5, "Read", "Bash"))
	clock = clock.Add(1500 * time.Millisecond)
	l.Observe(resultEvent("tu_Read", strings.Repeat("x", LargeToolResultBytes+1), false))
	l.Observe(resultEvent("tu_Read", "duplicate delivery", false)) // a replayed result changes nothing
	l.Observe(resultEvent("tu_Bash", "ok", true))
	l.Observe(resultEvent("tu_Unknown", "orphan", false)) // the native result is retained without a guessed request
	tools := l.Tools()
	if len(tools) != 3 {
		t.Fatalf("tools = %+v", tools)
	}
	read, bash := tools[0], tools[1]
	if !read.Completed || !read.Large || read.Latency != 1500*time.Millisecond || read.RequestOrdinal != 1 || len(read.ResultSHA256) != 16 {
		t.Fatalf("read = %+v", read)
	}
	if !bash.Completed || !bash.IsError || bash.Large || bash.ResultBytes == 0 {
		t.Fatalf("bash = %+v", bash)
	}
	if orphan := tools[2]; !orphan.Completed || orphan.RequestOrdinal != 0 || orphan.Name != "" {
		t.Fatalf("orphan must remain unresolved: %+v", orphan)
	}
	if l.Requests()[0].ToolCalls != 2 {
		t.Fatalf("the request must know how many calls it made: %+v", l.Requests()[0])
	}
}

func TestRequestLedgerIgnoresWhatItCannotAttribute(t *testing.T) {
	l := NewRequestLedger()
	l.Observe(Event{Type: "assistant", Raw: json.RawMessage(`not json`)})
	l.Observe(assistantEvent("", 1, 2, 3, 4)) // no message id: not a countable request
	l.Observe(Event{Type: "item.completed", Raw: json.RawMessage(`{"type":"item.completed"}`)})
	if len(l.Requests()) != 0 || len(l.Tools()) != 0 {
		t.Fatalf("a Codex stream and unattributable events must leave the ledger empty: %v %v", l.Requests(), l.Tools())
	}
}

// Every consumer reads the typed view DecodeEvent filled; none parses Raw
// again. Raw is corrupted after decoding to prove it.
func TestDecodedEventIsSharedAcrossConsumers(t *testing.T) {
	event := DecodeEvent(assistantEvent("m1", 1, 2, 3, 4, "Bash"))
	event.Raw = json.RawMessage(`not json`)
	ledger := NewRequestLedger()
	ledger.Observe(event)
	meter := NewContextMeter("")
	meter.Observe(event)
	if len(ledger.Requests()) != 1 || len(ledger.Tools()) != 1 || meter.Metrics.NativeRequests == nil || *meter.Metrics.NativeRequests != 1 || meter.Metrics.NativeToolCalls != 1 {
		t.Fatalf("decoded event was not reused: requests=%+v tools=%+v context=%+v", ledger.Requests(), ledger.Tools(), meter.Metrics)
	}

	system := DecodeEvent(Event{Raw: json.RawMessage(`{"type":"system","subtype":"init","model":"claude-haiku-4-5"}`)})
	system.Raw = json.RawMessage(`not json`)
	if model, ok := ObservedModel(system); !ok || model != "claude-haiku-4-5" {
		t.Fatalf("system event decoded again: %q %v", model, ok)
	}
	compact := DecodeEvent(Event{Raw: json.RawMessage(`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"auto","pre_tokens":9}}`)})
	compact.Raw = json.RawMessage(`not json`)
	if c, ok := ObservedCompaction(compact); !ok || c.Trigger != "auto" || c.PreTokens == nil || *c.PreTokens != 9 {
		t.Fatalf("compaction decoded again: %+v %v", c, ok)
	}

	item := DecodeEvent(Event{Raw: json.RawMessage(`{"type":"item.completed","item":{"id":"i1","type":"command_execution","command":"go test","exit_code":0,"status":"completed"}}`)})
	item.Raw = json.RawMessage(`not json`)
	codexMeter := NewContextMeter("")
	codexMeter.Observe(item)
	observed := NewObserver(Codex).Observe(item)
	if codexMeter.Metrics.NativeToolCalls != 1 || len(observed) != 1 || observed[0].Command != "go test" || !observed[0].Succeeded {
		t.Fatalf("Codex item decoded again: meter=%+v observed=%+v", codexMeter.Metrics, observed)
	}
}

// settle mimics the request tracer: every request except the newest is final
// and every completed tool is settled, then both are compacted.
func settle(l *RequestLedger) (requests int) {
	reqs := l.Requests()
	n := max(len(reqs)-1, 0)
	var done []string
	for _, tool := range l.Tools() {
		if tool.Completed {
			done = append(done, tool.ID)
		}
	}
	l.Compact(n, done)
	return n
}

// A replay older than any recent-ID window is still recognized: the ledger
// remembers every settled native ID of the turn, not only the latest 512.
func TestRequestLedgerRejectsReplayBeyondRecentWindow(t *testing.T) {
	l := NewRequestLedger()
	counted := 0
	for i := 0; i < 1500; i++ {
		id := "m" + strconv.Itoa(i)
		l.Observe(assistantEvent(id, 5, 10, 0, 1, "T"+strconv.Itoa(i)))
		l.Observe(resultEvent("tu_T"+strconv.Itoa(i), "ok", false))
		counted += settle(l)
	}
	// The first request and tool arrive again, 1,500 IDs later, with larger
	// counters as a late duplicate would.
	l.Observe(assistantEvent("m0", 5, 10, 0, 999, "T0"))
	l.Observe(resultEvent("tu_T0", "replayed", false))
	l.Observe(assistantEvent("m1500", 5, 10, 0, 1))
	counted += settle(l)
	if counted != 1500 || l.Dedup() != DedupExact {
		t.Fatalf("replayed request counted again: counted=%d dedup=%s", counted, l.Dedup())
	}
	if got := l.Tools(); len(got) != 0 {
		t.Fatalf("replayed tool result re-opened a settled tool: %+v", got)
	}
}

// One message arrives as several partial events; each counter keeps its
// largest value and the message stays one request with one tool call.
func TestRequestLedgerMergesPartialRequestUpdates(t *testing.T) {
	l := NewRequestLedger()
	l.Observe(assistantEvent("m1", 5, 100, 0, 3, "Read"))
	l.Observe(assistantEvent("m1", 5, 100, 20, 9, "Read"))
	l.Observe(assistantEvent("m1", 0, 0, 0, 4))
	got := l.Requests()
	if len(got) != 1 || got[0].Output != 9 || got[0].CacheWrite != 20 || got[0].ToolCalls != 1 || len(l.Tools()) != 1 {
		t.Fatalf("partial updates: %+v tools=%d", got, len(l.Tools()))
	}
}

// A tool whose live record was evicted keeps its call side, so a result that
// arrives later still correlates with its request and latency.
func TestRequestLedgerCorrelatesDelayedResultAfterEviction(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewRequestLedger()
	l.now = func() time.Time { return now }
	l.Observe(assistantEvent("m1", 5, 0, 0, 1, "Slow"))
	for i := 0; i < 10; i++ {
		l.Observe(assistantEvent("m"+strconv.Itoa(i+2), 5, 0, 0, 1, "Fast"+strconv.Itoa(i)))
	}
	if evicted := l.CompactPending(4); len(evicted) != 7 || evicted[0] != "tu_Slow" {
		t.Fatalf("evicted = %v", evicted)
	}
	now = now.Add(3 * time.Second)
	l.Observe(resultEvent("tu_Slow", "late", false))
	var slow *ToolRecord
	for _, tool := range l.Tools() {
		if tool.ID == "tu_Slow" {
			slow = &tool
		}
	}
	if slow == nil || !slow.Completed || slow.RequestOrdinal != 1 || slow.Name != "Slow" || !slow.StartedPreviously || slow.Latency != 3*time.Second {
		t.Fatalf("delayed result lost its call: %+v", slow)
	}
	if size := l.Size(); size.DormantTools != 6 {
		t.Fatalf("dormant calls = %d", size.DormantTools)
	}
}

// A very long stream keeps memory bounded: live records stay constant, the
// remembered IDs stop at nativeIDLimit, and coverage past it reads PARTIAL
// instead of claiming exact deduplication.
func TestRequestLedgerLargeStreamKeepsMemoryBounded(t *testing.T) {
	l := NewRequestLedger()
	total := nativeIDLimit + 2000
	for i := 0; i < total; i++ {
		l.Observe(assistantEvent("m"+strconv.Itoa(i), 1, 0, 0, 1))
		settle(l)
		if size := l.Size(); size.LiveRequests > 1 || size.SeenRequests > nativeIDLimit {
			t.Fatalf("request %d: memory grew: %+v", i, size)
		}
	}
	if l.Dedup() != DedupPartial {
		t.Fatal("coverage past the ID limit reported as exact")
	}
}
