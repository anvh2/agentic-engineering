package agent

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// continuation is the recorded turn of Benchmark V1 run T03-C1 (Claude Code
// 2.1.332, #185), reduced to message ids and counters. The agent left a test
// run in the background, so the harness woke the session twice after its first
// result: one process, three successful results, exit code 0.
func continuation(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile("testdata/bench-t03-claude-continuation.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func isResult(line string) bool { return strings.HasPrefix(line, `{"type":"result"`) }

// streamed replays lines as one per-turn process.
func streamed(lines []string) *claudeStream {
	s := &claudeStream{fresh: true}
	for _, line := range lines {
		s.line([]byte(line))
	}
	return s
}

// assertContinuationUsage checks the harness's own account of the whole turn:
// 3,621,517 processed tokens and $0.8573.
func assertContinuationUsage(t *testing.T, usage []Usage) {
	t.Helper()
	if len(usage) != 1 {
		t.Fatalf("one model ran: %+v", usage)
	}
	u := usage[0]
	if *u.UncachedInput != 106 || *u.CacheRead != 3_520_773 || *u.CacheWrite != 83_562 || *u.Output != 17_076 ||
		*u.CostUSDEstimate != 0.8572973 || u.Partial {
		t.Fatalf("usage = %d/%d/%d/%d $%v partial=%t", *u.UncachedInput, *u.CacheRead, *u.CacheWrite, *u.Output, *u.CostUSDEstimate, u.Partial)
	}
}

func TestContinuedClaudeTurnSucceedsWithItsWholeUsage(t *testing.T) {
	s := streamed(continuation(t))
	if s.result.NativeError != "" || !s.completed {
		t.Fatalf("a successful continuation failed the turn: completed=%t error=%q", s.completed, s.result.NativeError)
	}
	if s.result.FinalText != "result 2" {
		t.Fatalf("final text = %q, want the last result's", s.result.FinalText)
	}
	assertContinuationUsage(t, s.result.Usage)
}

// A replayed event is not more work, wherever in the turn it arrives.
func TestContinuedClaudeTurnIgnoresReplay(t *testing.T) {
	recorded := continuation(t)
	var twice []string
	for _, line := range recorded {
		twice = append(twice, line, line)
	}
	earlier := slices.Clone(recorded)
	for _, line := range recorded {
		if isResult(line) {
			earlier = append(earlier, line) // every result again, after the last one
		}
	}
	for name, lines := range map[string][]string{
		"each event twice": twice, "earlier results after the last": earlier, "the whole stream twice": append(slices.Clone(recorded), recorded...),
	} {
		t.Run(name, func(t *testing.T) {
			s := streamed(lines)
			if s.result.NativeError != "" || !s.completed {
				t.Fatalf("completed=%t error=%q", s.completed, s.result.NativeError)
			}
			assertContinuationUsage(t, s.result.Usage)
		})
	}
}

// A second, different result with no work before it is not a continuation.
func TestClaudeResultWithoutWorkIsStillADuplicate(t *testing.T) {
	recorded := continuation(t)
	first := slices.IndexFunc(recorded, isResult)
	s := streamed(append(slices.Clone(recorded[:first+1]), strings.Replace(recorded[first], "result 0", "another answer", 1)))
	if s.result.NativeError != errDuplicateResult {
		t.Fatalf("error = %q", s.result.NativeError)
	}
}

// The continuation's own failure fails the turn, and the failure of an earlier
// result is not hidden by a later success. Both keep what the turn used.
func TestContinuedClaudeTurnKeepsAFailure(t *testing.T) {
	failed := func(line string) string {
		return strings.Replace(strings.Replace(line, `"subtype":"success"`, `"subtype":"error_during_execution"`, 1), `"is_error":false`, `"is_error":true`, 1)
	}
	for _, which := range []int{0, 2} {
		lines := continuation(t)
		n := 0
		for i, line := range lines {
			if isResult(line) {
				if n == which {
					lines[i] = failed(line)
				}
				n++
			}
		}
		s := streamed(lines)
		if !strings.HasPrefix(s.result.NativeError, "Claude turn failed") {
			t.Fatalf("result %d failed but the turn reports %q", which, s.result.NativeError)
		}
		assertContinuationUsage(t, s.result.Usage)
	}
}

// A turn cut off inside a continuation (Stop, a crash) did not complete. Its
// usage is every request the stream showed, never less than the results before
// the cut reported, and marked partial.
func TestClaudeTurnCutOffInAContinuation(t *testing.T) {
	recorded := continuation(t)
	last := len(recorded) - 1 // the final result
	s := streamed(recorded[:last])
	if s.completed {
		t.Fatal("a continuation without a result counts as completed")
	}
	s.keepObservedRequests()
	if len(s.result.Usage) != 1 {
		t.Fatalf("usage = %+v", s.result.Usage)
	}
	u := s.result.Usage[0]
	if !u.Partial || u.SessionCumulative || *u.UncachedInput != 106 || *u.CacheRead != 3_520_773 || *u.CacheWrite != 83_562 {
		t.Fatalf("input is not the sum of the turn's requests: %+v", u)
	}
	// Output and cost are known up to the second result.
	if u.Output == nil || *u.Output != 16_900 || u.CostUSDEstimate == nil || *u.CostUSDEstimate != 0.8255764000000001 {
		t.Fatalf("output or cost of the completed part is lost: %+v", u)
	}
	s.keepObservedRequests()
	if len(s.result.Usage) != 1 || *s.result.Usage[0].CacheRead != 3_520_773 {
		t.Fatal("keeping the observed requests twice changed the usage")
	}
}

// A harness version that reports modelUsage per result, not per process, is
// recognised by the turn's own requests and added up.
func TestContinuedClaudeTurnAddsUpIncrementalReports(t *testing.T) {
	const (
		first   = `{"type":"assistant","session_id":"s","parent_tool_use_id":null,"message":{"id":"m1","model":"m","usage":{"input_tokens":1,"cache_read_input_tokens":10,"cache_creation_input_tokens":5}}}`
		second  = `{"type":"assistant","session_id":"s","parent_tool_use_id":null,"message":{"id":"m2","model":"m","usage":{"input_tokens":2,"cache_read_input_tokens":20,"cache_creation_input_tokens":6}}}`
		result1 = `{"type":"result","subtype":"success","session_id":"s","usage":{"input_tokens":1,"cache_read_input_tokens":10,"cache_creation_input_tokens":5,"output_tokens":7},"modelUsage":{"m":{"inputTokens":1,"cacheReadInputTokens":10,"cacheCreationInputTokens":5,"outputTokens":7,"costUSD":0.25}}}`
		result2 = `{"type":"result","subtype":"success","session_id":"s","usage":{"input_tokens":2,"cache_read_input_tokens":20,"cache_creation_input_tokens":6,"output_tokens":8},"modelUsage":{"m":{"inputTokens":2,"cacheReadInputTokens":20,"cacheCreationInputTokens":6,"outputTokens":8,"costUSD":0.5}}}`
	)
	s := streamed([]string{first, result1, second, result2})
	if s.result.NativeError != "" || len(s.result.Usage) != 1 {
		t.Fatalf("result = %+v", s.result)
	}
	u := s.result.Usage[0]
	if *u.UncachedInput != 3 || *u.CacheRead != 30 || *u.CacheWrite != 11 || *u.Output != 15 || *u.CostUSDEstimate != 0.75 {
		t.Fatalf("usage = %+v", u)
	}
}

// A resumed session's totals still include earlier turns after a continuation:
// the turn's proven tokens stay beside them.
func TestContinuedClaudeTurnOfAResumedSession(t *testing.T) {
	var lines []string
	for _, line := range continuation(t) {
		if isResult(line) {
			// Each modelUsage also totals an earlier turn of 1,000,000 cache reads.
			for _, total := range []struct{ own, session string }{{"2899999", "3899999"}, {"3337404", "4337404"}, {"3520773", "4520773"}} {
				line = strings.Replace(line, `"cacheReadInputTokens":`+total.own, `"cacheReadInputTokens":`+total.session, 1)
			}
		}
		lines = append(lines, line)
	}
	s := &claudeStream{resumed: true, fresh: true}
	for _, line := range lines {
		s.line([]byte(line))
	}
	want := TurnTokens{UncachedInput: 106, CacheRead: 3_520_773, CacheWrite: 83_562, Output: 17_076}
	if s.result.NativeError != "" || len(s.result.Usage) != 1 || !s.result.Usage[0].SessionCumulative ||
		s.result.Usage[0].Turn == nil || *s.result.Usage[0].Turn != want || *s.result.Usage[0].CacheRead != 4_520_773 {
		t.Fatalf("usage = %+v error=%q", s.result.Usage, s.result.NativeError)
	}
}

// The same turn through the adapter and a real process, for every way it can
// end. Its evidence holds each event once, in order.
func TestContinuedClaudeProcess(t *testing.T) {
	recording, err := filepath.Abs("testdata/bench-t03-claude-continuation.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	whole := len(continuation(t))
	for _, test := range []struct {
		ending   string
		events   int
		exitCode int
		partial  bool
		stopped  bool
	}{
		{ending: "complete", events: whole},
		{ending: "fail", events: whole, exitCode: 3},
		{ending: "crash", events: whole - 1, exitCode: 3, partial: true},
		{ending: "hang", events: whole - 1, partial: true, stopped: true},
	} {
		t.Run(test.ending, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			h := newSessionHarness(t, false)
			var seen []int
			result, err := ClaudeAdapter{}.Run(ctx, h.spec("CONTINUED "+recording+" "+test.ending), func(e Event) {
				seen = append(seen, e.Seq)
				if test.stopped && e.Seq == whole-1 {
					cancel() // the Director's Stop
				}
			})
			if err != nil || result.NativeError != "" || result.Interrupted != test.stopped {
				t.Fatalf("result = %+v, %v", result, err)
			}
			if !test.stopped && result.ExitCode != test.exitCode {
				t.Fatalf("exit code = %d", result.ExitCode)
			}
			if len(seen) != test.events || !slices.IsSorted(seen) {
				t.Fatalf("%d events: %v", len(seen), seen)
			}
			if !test.partial {
				assertContinuationUsage(t, result.Usage)
				return
			}
			if len(result.Usage) != 1 || !result.Usage[0].Partial || *result.Usage[0].CacheRead != 3_520_773 {
				t.Fatalf("usage = %+v", result.Usage)
			}
		})
	}
}
