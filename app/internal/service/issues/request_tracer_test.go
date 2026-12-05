package issues

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

type emitted struct {
	name       string
	attributes map[string]string
}

func nativeEvent(kind string, message map[string]any) agent.Event {
	raw, _ := json.Marshal(map[string]any{"type": kind, "message": message})
	return agent.Event{Type: kind, Raw: raw}
}

func assistant(id string, cacheRead, cacheWrite int64, tool string) agent.Event {
	var content []map[string]any
	if tool != "" {
		content = append(content, map[string]any{"type": "tool_use", "id": "tu_" + tool, "name": tool})
	}
	return nativeEvent("assistant", map[string]any{"id": id, "model": "claude-haiku-4-5-20251001", "content": content,
		"usage": map[string]int64{"input_tokens": 5, "cache_read_input_tokens": cacheRead, "cache_creation_input_tokens": cacheWrite, "output_tokens": 20}})
}

// Events must be emitted as the stream advances, not at the end of the turn: a
// request once its successor starts, a tool at its call and again at its result.
func TestRequestTracerEmitsWhileTheStreamAdvances(t *testing.T) {
	var out []emitted
	tracer := newRequestTracer(func(name, _ string, attributes map[string]string) {
		out = append(out, emitted{name, attributes})
	}, agent.NewRequestLedger())
	names := func() (got []string) {
		for _, e := range out {
			got = append(got, e.name+":"+e.attributes["ordinal"]+e.attributes["tool_use_id"])
		}
		return got
	}

	tracer.observe(assistant("m1", 0, 30_000, "Grep"))
	if got := names(); len(got) != 1 || got[0] != "tool.start:tu_Grep" {
		t.Fatalf("the tool must be visible at its call, the request only once final: %v", got)
	}
	tracer.observe(nativeEvent("user", map[string]any{"content": []map[string]any{{"type": "tool_result", "tool_use_id": "tu_Grep", "content": "found"}}}))
	if got := names(); len(got) != 2 || got[1] != "tool.call:tu_Grep" {
		t.Fatalf("the result must settle the tool immediately: %v", got)
	}
	tracer.observe(assistant("m2", 30_000, 500, ""))
	if got := names(); len(got) != 3 || got[2] != "model.request:1" {
		t.Fatalf("request 1 is final when request 2 starts: %v", got)
	}
	tracer.observe(assistant("m1", 0, 30_000, "Grep")) // delayed replay
	if got := names(); len(got) != 3 {
		t.Fatalf("a settled request must not be emitted twice: %v", got)
	}
	summary := tracer.finish(false)
	if got := names(); len(got) != 4 || got[3] != "model.request:2" {
		t.Fatalf("the last request is emitted when the turn finishes: %v", got)
	}
	if summary["requests_observed"] != "2" || summary["first_request_cache_state"] != agent.CacheColdStart {
		t.Fatalf("summary = %v", summary)
	}
	for _, e := range out {
		if e.name == "model.request" && e.attributes["evidence"] != "OBSERVED" {
			t.Fatalf("provenance missing: %v", e.attributes)
		}
	}
}

func TestRequestTracerRecordsACallThatNeverReturnedAndStreamsLongHistory(t *testing.T) {
	var out []emitted
	tracer := newRequestTracer(func(name, _ string, attributes map[string]string) {
		out = append(out, emitted{name, attributes})
	}, agent.NewRequestLedger())
	tracer.observe(assistant("m1", 0, 100, "Bash"))
	tracer.finish(false)
	var call map[string]string
	for _, e := range out {
		if e.name == "tool.call" {
			call = e.attributes
		}
	}
	if call == nil || call["completed"] != "false" {
		t.Fatalf("an unreturned call must be recorded as incomplete: %+v", out)
	}

	out = nil
	stream := newRequestTracer(func(name, _ string, attributes map[string]string) { out = append(out, emitted{name, attributes}) }, agent.NewRequestLedger())
	const count = 1200
	for i := 1; i <= count; i++ {
		stream.observe(assistant("m"+strconv.Itoa(i), 0, 10, ""))
		if pending := len(stream.ledger.Requests()); pending > 1 {
			t.Fatalf("request memory grew with the stream: %d", pending)
		}
	}
	summary := stream.finish(false)
	requests := 0
	for _, e := range out {
		if e.name == "model.request" {
			requests++
		}
	}
	if requests != count || summary["requests_observed"] != strconv.Itoa(count) {
		t.Fatalf("requests emitted = %d, summary = %v", requests, summary)
	}
}

func TestRequestTracerBoundsOutstandingToolsAndCorrelatesDelayedResults(t *testing.T) {
	var out []emitted
	tracer := newRequestTracer(func(name, _ string, attrs map[string]string) { out = append(out, emitted{name, attrs}) }, agent.NewRequestLedger())
	for i := 0; i < 600; i++ {
		tracer.observe(assistant("m"+strconv.Itoa(i), 0, 10, "Bash"+strconv.Itoa(i)))
	}
	if pending := len(tracer.ledger.Tools()); pending > 512 {
		t.Fatalf("unmatched tool memory grew without a bound: %d", pending)
	}
	tracer.observe(nativeEvent("user", map[string]any{"content": []map[string]any{{"type": "tool_result", "tool_use_id": "tu_Bash0", "content": "late"}}}))
	var unresolved, late bool
	for _, event := range out {
		if event.name == "tool.pending_unresolved" && event.attributes["tool_use_id"] == "tu_Bash0" {
			unresolved = true
		}
		// The evicted call kept its request, so the delayed result still
		// correlates instead of degrading to an uncorrelated record.
		if event.name == "tool.call" && event.attributes["tool_use_id"] == "tu_Bash0" && event.attributes["completed"] == "true" &&
			event.attributes["request_ordinal"] == "1" && event.attributes["correlation"] == "REQUEST" {
			late = true
		}
	}
	if !unresolved || !late {
		t.Fatalf("evicted start and delayed correlated result must both remain evidence: unresolved=%v late=%v", unresolved, late)
	}
	starts := 0
	for _, event := range out {
		if event.name == "tool.start" && event.attributes["tool_use_id"] == "tu_Bash0" {
			starts++
		}
	}
	if starts != 1 {
		t.Fatalf("delayed result re-emitted its start: %d", starts)
	}
}
