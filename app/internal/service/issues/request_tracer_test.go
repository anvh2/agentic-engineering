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
	tracer := newRequestTracer(func(name string, attributes map[string]string) {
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

func TestRequestTracerRecordsACallThatNeverReturnedAndCapsEvents(t *testing.T) {
	var out []emitted
	tracer := newRequestTracer(func(name string, attributes map[string]string) {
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
	capped := newRequestTracer(func(name string, attributes map[string]string) { out = append(out, emitted{name, attributes}) }, agent.NewRequestLedger())
	for i := 1; i <= maxTracedRequests+20; i++ {
		capped.observe(assistant("m"+strconv.Itoa(i), 0, 10, ""))
	}
	summary := capped.finish(false)
	requests := 0
	for _, e := range out {
		if e.name == "model.request" {
			requests++
		}
	}
	if requests != maxTracedRequests || summary["request_events_truncated"] != "true" {
		t.Fatalf("requests emitted = %d, summary = %v", requests, summary)
	}
}
