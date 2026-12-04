package agent

import (
	"encoding/json"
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

func TestDecodedClaudeMessageIsSharedAcrossConsumers(t *testing.T) {
	event := DecodeClaudeEvent(assistantEvent("m1", 1, 2, 3, 4, "Bash"))
	event.Raw = json.RawMessage(`not json`) // consumers must use the normalized message
	ledger := NewRequestLedger()
	ledger.Observe(event)
	meter := NewContextMeter("")
	meter.Observe(event)
	if len(ledger.Requests()) != 1 || len(ledger.Tools()) != 1 || meter.Metrics.NativeRequests == nil || *meter.Metrics.NativeRequests != 1 || meter.Metrics.NativeToolCalls != 1 {
		t.Fatalf("decoded event was not reused: requests=%+v tools=%+v context=%+v", ledger.Requests(), ledger.Tools(), meter.Metrics)
	}
}
