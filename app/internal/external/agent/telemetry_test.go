package agent

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func TestCodexNativeRequestsCountDistinctObservedResponses(t *testing.T) {
	meter := NewContextMeter("")
	for _, id := range []string{"turn#1", "turn#1", "turn#2", ""} {
		raw, err := json.Marshal(map[string]any{"id": id, "ordinal": 1, "input": 10, "reconciled": true})
		if err != nil {
			t.Fatal(err)
		}
		meter.Observe(Event{Type: "request.observed", Raw: raw})
	}
	if meter.Metrics.NativeRequests == nil || *meter.Metrics.NativeRequests != 2 || meter.Dedup() != DedupExact {
		t.Fatalf("Codex request observations = %+v, dedup %s", meter.Metrics, meter.Dedup())
	}
}

func TestContextMeterDeduplicatesWithoutRetainingPayload(t *testing.T) {
	meter := NewContextMeter("- standard.go | Go | standards | rules | knowledge/go.md")
	events := []string{
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","id":"c1","name":"mcp__agentic_engineering__get_objective","input":{}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"c1","content":"secret-content"}]}}`,
		`{"type":"assistant","message":{"id":"m2","content":[{"type":"tool_use","id":"r1","name":"Read","input":{"file_path":"/tmp/knowledge/go.md"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"r1","content":"rules"}]}}`,
	}
	for _, raw := range events {
		e := Event{Raw: json.RawMessage(raw)}
		meter.Observe(e)
		meter.Observe(e)
	}
	got := meter.Metrics
	if got.NativeRequests == nil || *got.NativeRequests != 2 || got.NativeToolCalls != 2 || got.KnowledgeReads != 1 || got.MCPRequestBytes != 2 || got.MCPResponseBytes != 16 {
		t.Fatalf("metrics %+v", got)
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "secret-content") || strings.Contains(string(data), "/tmp") {
		t.Fatal("sensitive payload leaked")
	}
	codex := NewContextMeter("")
	codex.Observe(Event{Raw: json.RawMessage(`{"type":"turn.completed","usage":{"input_tokens":100}}`)})
	if codex.Metrics.NativeRequests != nil {
		t.Fatal("invented Codex request count")
	}
}

// A long turn must not grow the meter with every ID it saw: request, call and
// result IDs are fixed-size digests, a Read's path lives only until its result,
// and a replay is still recognized after thousands of later IDs.
func TestContextMeterBookkeepingStaysBounded(t *testing.T) {
	meter := NewContextMeter("- standard.go | Go | standards | rules | knowledge/go.md")
	const n = 3000
	for i := range n {
		id := strconv.Itoa(i)
		meter.Observe(Event{
			Raw: json.RawMessage(`{"type":"assistant","message":{"id":"m` + id + `","content":[{"type":"tool_use","id":"r` + id + `","name":"Read","input":{"file_path":"/w/knowledge/go.md"}}]}}`),
		})
		meter.Observe(Event{
			Raw: json.RawMessage(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"r` + id + `","content":"x"}]}}`),
		})
	}
	if len(meter.pending) != 0 {
		t.Fatalf("settled Read paths retained: %d", len(meter.pending))
	}
	meter.Observe(Event{
		Raw: json.RawMessage(`{"type":"assistant","message":{"id":"m0","content":[{"type":"tool_use","id":"r0","name":"Read","input":{"file_path":"/w/knowledge/go.md"}}]}}`),
	})
	got := meter.Metrics
	if *got.NativeRequests != n || got.NativeToolCalls != n || got.KnowledgeReads != n || got.RepeatedKnowledgeReads != n-1 || meter.Dedup() != DedupExact {
		t.Fatalf("replay after %d IDs was not deduplicated exactly: %+v dedup=%s", n, got, meter.Dedup())
	}
}
