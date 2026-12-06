package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

type recordedCodexUpdate struct {
	ToolsCompletedBefore int              `json:"toolsCompletedBefore"`
	Total                codexAppCounters `json:"total"`
	Last                 codexAppCounters `json:"last"`
}

func loadCodexUsageFixture(t *testing.T) []recordedCodexUpdate {
	t.Helper()
	data, err := os.ReadFile("testdata/aep08-attempt3-codex-usage.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Updates []recordedCodexUpdate `json:"updates"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture.Updates
}

// replayCodexTurn feeds recorded usage counters and a constructed tool event
// sequence through the turn state and ledger. The counter fixture does not
// establish native notification ordering or per-request tool ownership.
func replayCodexTurn(t *testing.T, updates []recordedCodexUpdate, started, duplicate bool) (*codexTurnState, *RequestLedger) {
	t.Helper()
	ledger := NewRequestLedger()
	state := newCodexTurnState("thread-1", func(e Event) { ledger.Observe(e) })
	state.model = "gpt-5.6-luna"
	state.setTurnID("turn-1")
	message := func(method string, params map[string]any) codexRPC {
		params["threadId"], params["turnId"] = "thread-1", "turn-1"
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		return codexRPC{Method: method, Params: raw}
	}
	tool := 0
	for _, update := range updates {
		for range update.ToolsCompletedBefore {
			tool++
			item := map[string]any{"id": fmt.Sprintf("call-%d", tool), "type": "commandExecution", "command": "git status --short", "aggregatedOutput": "ok", "status": "completed"}
			if started {
				state.observe(message("item/started", map[string]any{"item": item}))
			}
			state.observe(message("item/completed", map[string]any{"item": item}))
		}
		usage := map[string]any{"tokenUsage": map[string]any{"total": update.Total, "last": update.Last}}
		state.observe(message("thread/tokenUsage/updated", usage))
		if duplicate {
			state.observe(message("thread/tokenUsage/updated", usage))
		}
	}
	return state, ledger
}

// The recorded AEP-08 Attempt 3 review counters: 28 model responses and
// 989,090 cumulative input tokens. Tool events are constructed for this test.
// Requests are the usage updates that advance the total; their sum is the
// turn's usage exactly, so nothing is counted twice.
func TestCodexRequestsReconcileWithTheRecordedTurn(t *testing.T) {
	updates := loadCodexUsageFixture(t)
	for name, tc := range map[string]struct{ started, duplicate bool }{
		"completions only":      {},
		"with starts":           {started: true},
		"duplicated updates":    {duplicate: true},
		"starts and duplicates": {started: true, duplicate: true},
	} {
		t.Run(name, func(t *testing.T) {
			state, ledger := replayCodexTurn(t, updates, tc.started, tc.duplicate)
			requests := ledger.Requests()
			if len(requests) != 28 {
				t.Fatalf("requests = %d, want 28", len(requests))
			}
			var input, cached, output, reasoning int64
			for i, r := range requests {
				if !r.Reconciled {
					t.Fatalf("request %d is not reconciled: %+v", i+1, r)
				}
				if want := 1; i < 27 && r.ToolCalls != want || i == 27 && r.ToolCalls != 0 {
					t.Fatalf("request %d tool calls = %d", i+1, r.ToolCalls)
				}
				input += r.Prompt
				cached += r.CacheRead
				output += r.Output
				reasoning += r.Reasoning
			}
			if input != 989090 || cached != 944128 || output != 8031 || reasoning != 4054 {
				t.Fatalf("request sums input %d cached %d output %d reasoning %d", input, cached, output, reasoning)
			}
			usage := state.snapshot().Usage
			if len(usage) != 1 || *usage[0].UncachedInput != 44962 || *usage[0].CacheRead != 944128 || *usage[0].Output != 8031 {
				t.Fatalf("turn usage = %+v", usage)
			}
			if got := ledger.Tools(); len(got) != 27 {
				t.Fatalf("tools = %d, want 27", len(got))
			} else if got[0].Name != "command:git" || !got[0].Completed || got[0].StartObserved != tc.started {
				t.Fatalf("tool = %+v", got[0])
			}
		})
	}
}

// A usage update is not a request by its name: one that does not advance the
// total is a repeat, and one whose last counters disagree with the advance is
// kept but marked unreconciled.
func TestCodexRequestsAreNotAssumedFromUpdateNames(t *testing.T) {
	var a codexAppUsage
	first := codexAppCounters{Input: 100, Cached: 40, Output: 5}
	if request, ok := a.advance(codexAppCounters{Input: 900, Cached: 400, Output: 50}, first); !ok || request.counters != first || !request.reconciled {
		t.Fatalf("first update of a continued thread counts its last counters: %+v %v", request, ok)
	}
	a.add(codexAppCounters{Input: 900, Cached: 400, Output: 50}, first)
	if _, ok := a.advance(codexAppCounters{Input: 900, Cached: 400, Output: 50}, first); ok {
		t.Fatal("a repeated update is a request")
	}
	next := codexAppCounters{Input: 1000, Cached: 500, Output: 60}
	if request, ok := a.advance(next, codexAppCounters{Input: 90, Cached: 100, Output: 10}); !ok || request.reconciled || request.counters.Input != 100 {
		t.Fatalf("a mismatching update: %+v %v", request, ok)
	}
}

func TestCodexCounterResetMarksTurnPartialAndNextTurnRecovers(t *testing.T) {
	var events []Event
	state := newCodexTurnState("thread-1", func(e Event) { events = append(events, e) })
	state.setTurnID("turn-1")
	update := func(s *codexTurnState, total, last codexAppCounters) {
		raw, err := json.Marshal(map[string]any{
			"threadId": "thread-1", "turnId": s.turnID,
			"tokenUsage": map[string]any{"total": total, "last": last},
		})
		if err != nil {
			t.Fatal(err)
		}
		s.observe(codexRPC{Method: "thread/tokenUsage/updated", Params: raw})
	}
	first := codexAppCounters{Input: 100, Cached: 20, Output: 5}
	update(state, first, first)
	update(state, first, first) // redelivery
	update(state, codexAppCounters{Input: 10, Cached: 2, Output: 1}, codexAppCounters{Input: 10, Cached: 2, Output: 1})
	update(state, codexAppCounters{Input: 200, Cached: 50, Output: 10}, first)
	if !state.snapshot().UsageUnverified || len(events) != 2 || events[0].Type != "request.observed" || events[1].Type != "request.unverified" {
		t.Fatalf("reset emitted a complete-looking request history: %+v, events=%+v", state.snapshot(), events)
	}
	next := newCodexTurnState("thread-1", func(e Event) { events = append(events, e) })
	next.setTurnID("turn-2")
	update(next, codexAppCounters{Input: 220, Cached: 60, Output: 15}, codexAppCounters{Input: 20, Cached: 10, Output: 5})
	if next.snapshot().UsageUnverified || len(next.snapshot().Usage) != 1 || len(events) != 3 || events[2].Type != "request.observed" {
		t.Fatalf("next turn did not establish a new valid baseline: %+v, events=%+v", next.snapshot(), events)
	}
}
