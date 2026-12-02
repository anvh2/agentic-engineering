package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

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
