package workflow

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

func codexEvent(kind string, body map[string]any) agent.Event {
	body["type"] = kind
	raw, _ := json.Marshal(body)
	return agent.Event{Type: kind, Raw: raw}
}

// A Codex turn reports each tool when it finishes and the response's usage
// after it. The requests carry the tool count; a tool without an observed start
// has no latency and no tool.start; a repeated update is not a second request.
func TestRequestTracerRecordsCodexRequestsAndTools(t *testing.T) {
	var out []emitted
	tracer := newRequestTracer(func(name, _ string, attributes map[string]string) {
		out = append(out, emitted{name, attributes})
	}, agent.NewRequestLedger())
	item := func(kind, id string) agent.Event {
		return codexEvent(kind, map[string]any{"item": map[string]any{"id": id, "type": "command_execution", "command": "git status --short", "aggregated_output": "ok", "exit_code": 0}})
	}
	request := func(n int, input, cached, output int64) agent.Event {
		return codexEvent("request.observed", map[string]any{"id": "turn-1#" + strconv.Itoa(n), "ordinal": n, "model": "gpt-5.6-luna",
			"input": input, "cached": cached, "output": output, "reasoning": 3, "reconciled": true})
	}
	tracer.observe(item("item.started", "c1"))
	tracer.observe(item("item.completed", "c1"))
	tracer.observe(item("item.completed", "c2")) // no start was reported
	tracer.observe(request(1, 1000, 400, 50))
	tracer.observe(request(1, 1000, 400, 50)) // a repeated update
	tracer.observe(request(2, 1200, 1000, 20))
	summary := tracer.finish(false)

	count := map[string][]emitted{}
	for _, e := range out {
		count[e.name] = append(count[e.name], e)
	}
	if len(count["model.request"]) != 2 || len(count["tool.call"]) != 2 || len(count["tool.start"]) != 1 {
		t.Fatalf("events = %d requests, %d tool calls, %d tool starts", len(count["model.request"]), len(count["tool.call"]), len(count["tool.start"]))
	}
	first := count["model.request"][0].attributes
	if first["tool_calls"] != "2" || first["input_tokens"] != "600" || first["cache_read_tokens"] != "400" || first["prompt_tokens"] != "1000" ||
		first["reasoning_tokens"] != "3" || first["reconciled"] != "true" || first["cache_state"] != agent.CacheWarmStart {
		t.Fatalf("request 1 = %v", first)
	}
	if second := count["model.request"][1].attributes; second["tool_calls"] != "0" || second["cache_state"] != agent.CacheHit {
		t.Fatalf("request 2 = %v", second)
	}
	for _, e := range count["tool.call"] {
		_, hasLatency := e.attributes["latency_ms"]
		started := e.attributes["tool_use_id"] == "c1"
		if hasLatency != started || e.attributes["correlation"] != "UNAVAILABLE" || e.attributes["tool"] != "command:git" {
			t.Fatalf("tool call = %v", e.attributes)
		}
	}
	if summary["request_granularity"] != "REQUEST" || summary["requests_observed"] != "2" {
		t.Fatalf("summary = %v", summary)
	}
}

// Tool calls without any per-request usage (a Codex exec stream) are recorded,
// and the turn says its requests are unavailable.
func TestRequestTracerReportsToolOnlyGranularity(t *testing.T) {
	tracer := newRequestTracer(func(string, string, map[string]string) {}, agent.NewRequestLedger())
	tracer.observe(codexEvent("item.completed", map[string]any{"item": map[string]any{"id": "c1", "type": "command_execution", "command": "go test ./...", "exit_code": 0}}))
	summary := tracer.finish(false)
	if summary["request_granularity"] != "TOOL" || summary["requests_observed"] != "0" {
		t.Fatalf("summary = %v", summary)
	}
	if _, ok := summary["first_request_cache_state"]; ok {
		t.Fatalf("request-derived attributes without a request: %v", summary)
	}
}

func TestRequestTracerMarksCounterResetAsPartial(t *testing.T) {
	tracer := newRequestTracer(func(string, string, map[string]string) {}, agent.NewRequestLedger())
	tracer.observe(codexEvent("request.observed", map[string]any{"id": "t#1", "ordinal": 1, "input": 100, "cached": 20, "reconciled": true}))
	tracer.observe(agent.Event{Type: "request.unverified"})
	if summary := tracer.finish(false); summary["request_granularity"] != "PARTIAL" || summary["requests_observed"] != "1" {
		t.Fatalf("reset was reported as complete: %v", summary)
	}
}

// A Claude request carries the final output the transcript reported before its
// successor began (FINAL); without it the streamed count is marked as a lower
// bound. A Codex response from the session record is final and carries its
// own tool count, not every tool the stream reported before the record.
func TestRequestTracerMarksWhetherOutputIsFinal(t *testing.T) {
	var out []emitted
	tracer := newRequestTracer(func(name, _ string, attributes map[string]string) {
		if name == "model.request" {
			out = append(out, emitted{name, attributes})
		}
	}, agent.NewRequestLedger())
	final := func(id string, output int64) agent.Event {
		return codexEvent(agent.EventRequestFinal, map[string]any{"id": id, "output": output, "source": "claude-transcript"})
	}
	tracer.observe(assistant("m1", 0, 31_645, "Bash")) // streamed output 20
	tracer.observe(final("m1", 139))
	tracer.observe(assistant("m2", 31_645, 2_863, ""))
	tracer.observe(final("m1", 1)) // late: m1 was already emitted
	tracer.observe(item("c1"))
	tracer.observe(item("c2"))
	tracer.observe(codexEvent("request.observed", map[string]any{"id": "resp_1", "ordinal": 1, "input": 25_458, "output": 326,
		"reasoning": 149, "reconciled": true, "tool_calls": 1, "source": "codex-rollout"}))
	tracer.finish(false)

	if len(out) != 3 {
		t.Fatalf("requests = %d", len(out))
	}
	for i, want := range []struct{ output, evidence, tools string }{{"139", "FINAL", "1"}, {"20", "STREAM_LOWER_BOUND", "0"}, {"326", "FINAL", "1"}} {
		a := out[i].attributes
		if a["output_tokens"] != want.output || a["output_evidence"] != want.evidence || a["tool_calls"] != want.tools {
			t.Fatalf("request %d = %v, want output %s (%s) with %s tools", i+1, a, want.output, want.evidence, want.tools)
		}
	}
}

func item(id string) agent.Event {
	return codexEvent("item.completed", map[string]any{"item": map[string]any{"id": id, "type": "command_execution", "command": "ls", "exit_code": 0}})
}

// An issue about bearer tokens is an ordinary issue. The telemetry store refuses
// text that looks like a credential, and one refused name loses the whole
// attempt's trace, so the title is left out and the key names the trace.
func TestTraceNameKeepsATitleTheStoreWouldRefuseOutOfTheName(t *testing.T) {
	for _, tc := range []struct{ title, want string }{
		{"Add a changelog", "FIX-01 Add a changelog"},
		{"Fix bearer token handling", "FIX-01"},
		{"Rotate API_KEY=old", "FIX-01"},
		{"two\nlines", "FIX-01"},
	} {
		if got := traceName("FIX-01", tc.title); got != tc.want {
			t.Errorf("traceName(%q) = %q, want %q", tc.title, got, tc.want)
		}
	}
}
