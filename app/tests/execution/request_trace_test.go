package execution_test

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

type batchSink struct {
	mu      sync.Mutex
	batches []observability.Batch
}

func (b *batchSink) Ingest(_ context.Context, batch observability.Batch) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.batches = append(b.batches, batch)
	return nil
}

func (b *batchSink) events(name string) []observability.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []observability.Event
	for _, batch := range b.batches {
		for _, e := range batch.Events {
			if e.Name == name {
				out = append(out, e)
			}
		}
	}
	return out
}

func (b *batchSink) spanAttributes() []map[string]string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []map[string]string
	for _, batch := range b.batches {
		for _, o := range batch.SpanOutcomes {
			if o.Attributes["request_granularity"] != "" {
				out = append(out, o.Attributes)
			}
		}
	}
	return out
}

// claudeTurn scripts the stream of one Claude turn: model requests with their
// own usage, and one tool call whose result arrives after the first request.
func claudeTurn(tool string, resultBytes int, requests ...[4]int64) func(context.Context, agent.TurnSpec) ([]agent.Event, error) {
	return func(_ context.Context, _ agent.TurnSpec) ([]agent.Event, error) {
		var events []agent.Event
		add := func(kind string, message map[string]any) {
			raw, _ := json.Marshal(map[string]any{"type": kind, "message": message})
			events = append(events, agent.Event{Seq: len(events) + 1, Type: kind, Raw: raw})
		}
		for i, r := range requests {
			var content []map[string]any
			if i == 0 && tool != "" {
				content = append(content, map[string]any{"type": "tool_use", "id": "tu_" + tool, "name": tool, "input": map[string]any{}})
			}
			add("assistant", map[string]any{"id": "msg_" + strconv.Itoa(len(events)), "model": "claude-haiku-4-5-20251001", "content": content,
				"usage": map[string]int64{"input_tokens": r[0], "cache_read_input_tokens": r[1], "cache_creation_input_tokens": r[2], "output_tokens": r[3]}})
			if i == 0 && tool != "" {
				add("user", map[string]any{"content": []map[string]any{{"type": "tool_result", "tool_use_id": "tu_" + tool, "content": string(make([]byte, resultBytes))}}})
			}
		}
		return events, nil
	}
}

// Scenario: every native model request and tool call becomes a trace event with
// its own tokens, cache state and result size, and a resumed turn that starts
// from a cold cache is recorded as such without a cause being asserted.
func TestRequestsAndToolCallsAreTracedAndAResumeColdStartIsFlagged(t *testing.T) {
	sink := &batchSink{}
	recorder, err := tracing.New(sink, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: teammodel.HarnessClaude,
		ReviewerHarness: teammodel.HarnessCodex,
		Description:     testCriteria,
		Tracer:          recorder,
	})
	first := f.Implement(map[string]string{"0/hello.txt": "draft\n"})
	first.Observe = claudeTurn("Read", 40_000, [4]int64{5, 0, 30_000, 20}, [4]int64{5, 30_000, 500, 30})
	f.AssigneeAdapter().Queue(first)
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil))
	second := f.Implement(change)
	// The resumed turn reads nothing from cache and rewrites its whole prompt.
	second.Observe = claudeTurn("", 0, [4]int64{5, 0, 31_000, 20}, [4]int64{5, 31_000, 200, 30})
	f.AssigneeAdapter().Queue(second)
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}

	requests := sink.events("model.request")
	if len(requests) != 4 {
		t.Fatalf("model.request events = %d, want 4", len(requests))
	}
	states := make([]string, len(requests))
	for i, e := range requests {
		states[i] = e.Attributes["cache_state"]
		if e.Attributes["evidence"] != "OBSERVED" || e.Attributes["cache_state_evidence"] != "DERIVED" {
			t.Fatalf("evidence provenance missing: %v", e.Attributes)
		}
	}
	if want := []string{agent.CacheColdStart, agent.CacheHit, agent.CacheColdStart, agent.CacheHit}; !equalStrings(states, want) {
		t.Fatalf("cache states = %v, want %v", states, want)
	}
	tools := sink.events("tool.call")
	if len(tools) != 1 || tools[0].Attributes["tool"] != "Read" || tools[0].Attributes["large_result"] != "true" || tools[0].Attributes["completed"] != "true" || tools[0].Attributes["request_ordinal"] != "1" {
		t.Fatalf("tool events = %+v", tools)
	}
	var coldResumed, codexUnavailable int
	for _, attrs := range sink.spanAttributes() {
		if attrs["resume_cache_cold"] == "true" {
			coldResumed++
		}
		if attrs["request_granularity"] == "UNAVAILABLE" {
			codexUnavailable++
		}
	}
	if coldResumed != 1 {
		t.Fatalf("exactly the resumed assignee turn is cold: %d", coldResumed)
	}
	if codexUnavailable != 2 {
		t.Fatalf("Codex streams carry no per-request data and must say so: %d", codexUnavailable)
	}
	// Request events never feed the usage ledger.
	sink.mu.Lock()
	defer sink.mu.Unlock()
	for _, batch := range sink.batches {
		for _, u := range batch.Usage {
			if u.Provider != observability.ProviderAgentMock && u.SpanUID != "" && u.OutputTokens != nil && *u.OutputTokens == 20 {
				t.Fatalf("a per-request figure leaked into the usage ledger: %+v", u)
			}
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
