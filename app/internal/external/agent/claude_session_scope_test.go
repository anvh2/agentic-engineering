package agent

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Regression tests for AEP-08 Attempt 2. They run the stand-in harness, so they
// prove the runtime's routing and accounting, never the real CLI's behaviour.

// A persistent turn records whether it reused a live process or started one,
// and a process started to resume a session gets that session's bootstrap
// back: Claude Code 2.1.59 keeps --append-system-prompt only in the process.
func TestPersistentTurnRecordsProcessRouteAndKeepsTheBootstrap(t *testing.T) {
	h := newSessionHarness(t, false)
	create := h.spec("create")
	create.Instructions = "Role: Developer"
	first, err := h.pool.Run(context.Background(), create, nil)
	if err != nil || first.ProcessReused || !strings.Contains(first.FinalText, "append=1") {
		t.Fatalf("CREATE starts a process with the bootstrap once: %+v %v", first, err)
	}

	resume := h.spec("reuse")
	resume.NewSessionID, resume.NativeSessionID = "", "native-1"
	resume.SessionInstructions = "Role: Developer"
	second, err := h.pool.Run(context.Background(), resume, nil)
	if err != nil || !second.ProcessReused || pidOf(t, second) != pidOf(t, first) {
		t.Fatalf("REUSE runs in the live process and says so: %+v %v", second, err)
	}

	h.pool.Evict("ses_1") // what the idle timer does after 5 minutes
	third, err := h.pool.Run(context.Background(), resume, nil)
	if err != nil || third.ProcessReused || pidOf(t, third) == pidOf(t, first) {
		t.Fatalf("after eviction a new process resumes the session: %+v %v", third, err)
	}
	if !strings.Contains(third.FinalText, "resume=true") || !strings.Contains(third.FinalText, "append=1") {
		t.Fatalf("the resuming process must get the session bootstrap exactly once: %q", third.FinalText)
	}
	if third.NativeSessionID != first.NativeSessionID {
		t.Fatalf("the native session must continue: %q then %q", first.NativeSessionID, third.NativeSessionID)
	}
}

// Usage of a persistent turn counts when, and only when, the turn's own
// requests account for it exactly; a repeated message is counted once.
func TestPersistentClaudeUsageCountsOnlyWhenScopedToTheTurn(t *testing.T) {
	h := newSessionHarness(t, false)
	first, err := h.pool.Run(context.Background(), h.spec("SCOPED one"), nil)
	if err != nil || first.UsageUnverified || len(first.Usage) != 1 {
		t.Fatalf("turn-scoped usage must be recorded: %+v %v", first, err)
	}
	if u := first.Usage[0]; *u.UncachedInput != 4 || *u.CacheRead != 200 || *u.CacheWrite != 20 || u.SessionCumulative {
		t.Fatalf("usage must be the turn's own counters: %+v", u)
	}
	second, err := h.pool.Run(context.Background(), h.spec("SCOPED two"), nil)
	if err != nil || !second.ProcessReused || second.UsageUnverified {
		t.Fatalf("a reused process that reports per turn is verified too: %+v %v", second, err)
	}

	cumulative := newSessionHarness(t, false)
	if r, err := cumulative.pool.Run(context.Background(), cumulative.spec("CUMULATIVE one"), nil); err != nil || r.UsageUnverified {
		t.Fatalf("a process's first turn is its whole lifetime: %+v %v", r, err)
	}
	r, err := cumulative.pool.Run(context.Background(), cumulative.spec("CUMULATIVE two"), nil)
	if err != nil || !r.UsageUnverified {
		t.Fatalf("a process-cumulative report must stay unverified, never summed: %+v %v", r, err)
	}
}

// The scope check reads the stream itself: duplicate events of one message,
// sub-agent requests and a terminal total that disagrees with modelUsage are
// each handled without double counting.
func TestClaudeTurnScopeFromStream(t *testing.T) {
	const (
		request = `{"type":"assistant","session_id":"s","parent_tool_use_id":null,"message":{"id":"%s","usage":{"input_tokens":1,"cache_read_input_tokens":50,"cache_creation_input_tokens":5}}}`
		result  = `{"type":"result","subtype":"success","session_id":"s","usage":{"input_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d},"modelUsage":{"m":{"inputTokens":%d,"cacheReadInputTokens":%d,"cacheCreationInputTokens":%d}}}`
		sidecar = `{"type":"assistant","session_id":"s","parent_tool_use_id":"toolu_1","message":{"id":"sub","usage":{"input_tokens":9,"cache_read_input_tokens":900,"cache_creation_input_tokens":90}}}`
	)
	sprintf := func(format string, a ...any) []byte { return []byte(fmt.Sprintf(format, a...)) }
	cases := map[string]struct {
		lines [][]byte
		want  bool
	}{
		"duplicate events of one message count once": {[][]byte{sprintf(request, "a"), sprintf(request, "a"), sprintf(request, "b"),
			sprintf(result, 2, 100, 10, 2, 100, 10)}, true},
		"sub-agent requests are not main-thread requests": {[][]byte{sprintf(request, "a"), sprintf(sidecar),
			sprintf(result, 1, 50, 5, 1, 50, 5)}, true},
		"a larger terminal total is not this turn's": {[][]byte{sprintf(request, "a"),
			sprintf(result, 2, 100, 10, 2, 100, 10)}, false},
		"modelUsage must carry the same counters": {[][]byte{sprintf(request, "a"),
			sprintf(result, 1, 50, 5, 2, 100, 10)}, false},
		"no requests, no scope": {[][]byte{sprintf(result, 1, 50, 5, 1, 50, 5)}, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := &claudeStream{}
			for _, line := range c.lines {
				s.line(line)
			}
			if got := s.turnScoped(); got != c.want {
				t.Fatalf("turnScoped = %v, want %v", got, c.want)
			}
		})
	}
}

// The three persistent Claude turns of AEP-08 Attempt 2, reduced to message ids
// and usage counters (testdata/aep08-attempt2-claude-turn*.jsonl). Each terminal
// report equals the sum of its own requests, so all three are turn-scoped; the
// runtime dropped them as unverified at the time. Claude Code 2.1.59.
func TestAEP08Attempt2ClaudeUsageIsTurnScoped(t *testing.T) {
	want := []struct{ cacheRead, cacheWrite, models int64 }{{341_723, 27_076, 2}, {519_160, 40_251, 2}, {357_382, 49_834, 2}}
	for i, w := range want {
		data, err := os.ReadFile(fmt.Sprintf("testdata/aep08-attempt2-claude-turn%d.jsonl", i+1))
		if err != nil {
			t.Fatal(err)
		}
		s := &claudeStream{resumed: true}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			s.line([]byte(line))
		}
		if s.result.NativeError != "" || !s.turnScoped() {
			t.Fatalf("turn %d: scoped=%v error=%q", i+1, s.turnScoped(), s.result.NativeError)
		}
		var main *Usage
		for j := range s.result.Usage {
			if s.result.Usage[j].Model == "claude-sonnet-4-6" {
				main = &s.result.Usage[j]
			}
		}
		if main == nil || int64(len(s.result.Usage)) != w.models || *main.CacheRead != w.cacheRead || *main.CacheWrite != w.cacheWrite {
			t.Fatalf("turn %d usage: %+v", i+1, s.result.Usage)
		}
	}
}

// replayClaude feeds a reduced native stream (testdata) to a persistent turn's
// stream and finishes it as the persistent session does.
func replayClaude(t *testing.T, name string, interrupted bool) TurnResult {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	s := &claudeStream{resumed: true} // every persistent turn is streamed as resumed
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		s.line([]byte(line))
	}
	s.result.Interrupted = interrupted
	return (&claudeSession{}).finish(s)
}

// replayClaudeProcess replays a recorded turn as a persistent turn whose
// process was, or was not, started for it. version, when set, replaces the
// recorded Claude Code version.
func replayClaudeProcess(t *testing.T, name string, fresh bool, version string) TurnResult {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if version != "" {
		data = []byte(strings.Replace(string(data), `"claude_code_version":"2.1.59"`, `"claude_code_version":"`+version+`"`, 1))
	}
	s := &claudeStream{resumed: true, fresh: fresh}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		s.line([]byte(line))
	}
	return (&claudeSession{}).finish(s)
}

func usageOf(t *testing.T, r TurnResult, model string) Usage {
	t.Helper()
	for _, u := range r.Usage {
		if u.Model == model {
			return u
		}
	}
	t.Fatalf("no usage for %s in %+v", model, r.Usage)
	return Usage{}
}

// #125, AEP-07 attempts 16 and 17 (Claude Code 2.1.332, persistent). Each
// terminal usage equals the sum of the turn's own requests, while modelUsage is
// the session total (it includes the turns before, across process restarts).
// The turn's tokens are proven, so the usage must not be dropped as unverified.
func TestAEP07PersistentSessionTotalsKeepTheTurnsProvenTokens(t *testing.T) {
	for _, c := range []struct {
		file string
		want TurnTokens
	}{
		{"aep07-a16-claude-respond.jsonl", TurnTokens{UncachedInput: 14, CacheRead: 768_458, CacheWrite: 14_467, Output: 4_490}},
		{"aep07-a16-claude-handoff.jsonl", TurnTokens{UncachedInput: 8, CacheRead: 349_968, CacheWrite: 5_741, Output: 1_925}},
		{"aep07-a17-claude-respond.jsonl", TurnTokens{UncachedInput: 30, CacheRead: 1_825_951, CacheWrite: 134_090, Output: 3_697}},
	} {
		t.Run(c.file, func(t *testing.T) {
			r := replayClaude(t, c.file, false)
			if r.NativeError != "" || r.UsageUnverified {
				t.Fatalf("proven turn usage was rejected: unverified=%v error=%q", r.UsageUnverified, r.NativeError)
			}
			u := usageOf(t, r, "claude-sonnet-5-5")
			if !u.SessionCumulative || u.Turn == nil || *u.Turn != c.want || u.Partial {
				t.Fatalf("usage must carry the session total and the turn's own tokens: %+v turn=%+v", u, u.Turn)
			}
		})
	}
	// A fresh persistent session's first turn reports its own counters.
	r := replayClaude(t, "aep07-a15-claude-implement.jsonl", false)
	if u := usageOf(t, r, "claude-sonnet-5-5"); r.UsageUnverified || u.SessionCumulative || u.Turn != nil || *u.CacheRead != 3_834_032 {
		t.Fatalf("first turn: unverified=%v %+v", r.UsageUnverified, u)
	}
}

// #125, AEP-07 attempt 14 revise (Claude Code 2.1.59, a process started for
// the turn): an auto-compaction ran in the turn. Its request is in modelUsage
// but neither in the stream nor in the terminal usage. 2.1.59 totals the
// invocation alone, and this invocation ran only this turn, so the whole report
// is the turn's: the main model with the compaction, the auxiliary model, and
// both costs, which sum to total_cost_usd.
func TestAEP07CompactedTurnOfAFreshProcessIsChargedInFull(t *testing.T) {
	r := replayClaudeProcess(t, "aep07-a14-claude-revise-compacted.jsonl", true, "")
	if r.NativeError != "" || r.UsageUnverified || len(r.Usage) != 2 {
		t.Fatalf("the invocation's report is the turn's: unverified=%v error=%q usage=%+v", r.UsageUnverified, r.NativeError, r.Usage)
	}
	var cost float64
	for _, c := range []struct {
		model                      string
		input, read, write, output int64
	}{
		{"claude-haiku-4-5-20251001", 1_463, 0, 0, 128},
		{"claude-sonnet-4-6", 45, 3_140_846, 360_493, 23_492},
	} {
		u := usageOf(t, r, c.model)
		if u.Partial || u.SessionCumulative || u.Turn != nil || *u.UncachedInput != c.input || *u.CacheRead != c.read ||
			*u.CacheWrite != c.write || *u.Output != c.output || u.CostUSDEstimate == nil {
			t.Fatalf("%s must carry the invocation's counters and cost: %+v", c.model, u)
		}
		cost += *u.CostUSDEstimate
	}
	if fmt.Sprintf("%.8f", cost) != "4.41313225" {
		t.Fatalf("model costs %.8f must sum to total_cost_usd 4.41313225", cost)
	}
	if peak := usageOf(t, r, "claude-sonnet-4-6").PeakContext; peak == nil || *peak == 0 {
		t.Fatalf("the main model keeps the peak context of its requests")
	}
}

// The same report from a process that ran earlier turns, or from a Claude Code
// version without recorded invocation semantics, may total more than this
// turn: only the main-thread tokens are proven. They are kept beside the
// totals, and core decides whether the totals are the session's.
func TestCompactedTurnKeepsOnlyItsProvenTokensOtherwise(t *testing.T) {
	want := TurnTokens{UncachedInput: 42, CacheRead: 3_140_846, CacheWrite: 211_093, Output: 18_056}
	for _, c := range []struct {
		name    string
		fresh   bool
		version string
	}{
		{"reused process", false, ""},
		{"session-total version", true, "2.1.332"},
		{"unrecorded version", true, "2.1.60"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := replayClaudeProcess(t, "aep07-a14-claude-revise-compacted.jsonl", c.fresh, c.version)
			if r.NativeError != "" || r.UsageUnverified {
				t.Fatalf("proven turn usage was rejected: unverified=%v error=%q", r.UsageUnverified, r.NativeError)
			}
			u := usageOf(t, r, "claude-sonnet-4-6")
			if u.Turn == nil || *u.Turn != want || !u.SessionCumulative {
				t.Fatalf("main model must carry the proven turn tokens: %+v turn=%+v", u, u.Turn)
			}
		})
	}
}

// #125, M0.1 audit: 8 of the 18 completed Claude Code 2.1.59 turns retained by
// the owner app report more uncached input in modelUsage than their streamed
// requests, without a compaction. This one resumed its native session in a new
// process; its report excludes the earlier turn and is charged in full.
func TestResumedFreshProcessIsChargedItsUnstreamedInput(t *testing.T) {
	r := replayClaudeProcess(t, "claude-2159-resumed-unstreamed-input.jsonl", true, "")
	if r.UsageUnverified || len(r.Usage) != 1 {
		t.Fatalf("the invocation's report is the turn's: %+v", r)
	}
	u := r.Usage[0]
	if u.Partial || u.SessionCumulative || u.Turn != nil || *u.UncachedInput != 14_104 || *u.CacheRead != 5_533_691 ||
		*u.CacheWrite != 129_120 || *u.Output != 18_468 || u.CostUSDEstimate == nil || *u.CostUSDEstimate != 0.8212131 {
		t.Fatalf("usage must be the invocation's: %+v", u)
	}
}

// An interrupted turn has no terminal report. The input counters of each
// main-thread request it streamed are exact, so they are kept as partial usage;
// output (streamed counts are incomplete) and cost stay unknown. AEP-07
// attempt 13 (Claude Code 2.1.59): 60 requests before the interruption.
func TestInterruptedClaudeTurnKeepsObservedRequestsAsPartialUsage(t *testing.T) {
	r := replayClaude(t, "aep07-a13-claude-interrupted.jsonl", true)
	if len(r.Usage) != 1 {
		t.Fatalf("one main-thread model was observed: %+v", r.Usage)
	}
	u := r.Usage[0]
	if u.Model != "claude-sonnet-4-6" || !u.Partial || u.SessionCumulative || u.Turn != nil {
		t.Fatalf("usage must be marked partial and turn-scoped: %+v", u)
	}
	if *u.UncachedInput != 62 || *u.CacheRead != 4_709_885 || *u.CacheWrite != 175_885 {
		t.Fatalf("input counters: %d %d %d", *u.UncachedInput, *u.CacheRead, *u.CacheWrite)
	}
	if u.Output != nil || u.Reasoning != nil || u.CostUSDEstimate != nil {
		t.Fatalf("unobserved counters must stay unknown, never zero: %+v", u)
	}
	if r.UsageUnverified {
		t.Fatalf("partial usage is marked as such, not dropped as unverified")
	}
}

// replayLines replays a minimal stream as a persistent turn.
func replayLines(fresh bool, lines ...string) TurnResult {
	s := &claudeStream{resumed: true, fresh: fresh}
	for _, line := range lines {
		s.line([]byte(line))
	}
	return (&claudeSession{}).finish(s)
}

// A sub-agent's requests (parent_tool_use_id set) are not the turn's main
// thread, but their model is in modelUsage and can read more context than the
// main model. The main model is the one the main-thread requests name, not the
// largest report (#125, M0.1 review). The "<synthetic>" notice is no model.
const (
	subAgentInit     = `{"type":"system","subtype":"init","session_id":"s","claude_code_version":"%s"}`
	subAgentMain1    = `{"type":"assistant","session_id":"s","parent_tool_use_id":null,"message":{"id":"m1","model":"claude-sonnet-4-6","usage":{"input_tokens":2,"cache_read_input_tokens":20000,"cache_creation_input_tokens":600,"output_tokens":1}}}`
	subAgentMain2    = `{"type":"assistant","session_id":"s","parent_tool_use_id":null,"message":{"id":"m2","model":"claude-sonnet-4-6","usage":{"input_tokens":3,"cache_read_input_tokens":30000,"cache_creation_input_tokens":400,"output_tokens":1}}}`
	subAgentNotice   = `{"type":"assistant","session_id":"s","parent_tool_use_id":null,"message":{"id":"n1","model":"<synthetic>","usage":{"input_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"output_tokens":0}}}`
	subAgentSide     = `{"type":"assistant","session_id":"s","parent_tool_use_id":"toolu_1","message":{"id":"x1","model":"claude-haiku-4-5","usage":{"input_tokens":400,"cache_read_input_tokens":2000000,"cache_creation_input_tokens":%d,"output_tokens":9}}}`
	subAgentResultFm = `{"type":"result","subtype":"success","is_error":false,"session_id":"s","result":"ok","usage":{"input_tokens":5,"cache_read_input_tokens":50000,"cache_creation_input_tokens":1000,"output_tokens":300},"modelUsage":{"claude-sonnet-4-6":{"inputTokens":%d,"cacheReadInputTokens":%d,"cacheCreationInputTokens":%d,"outputTokens":%d,"costUSD":0.5},"claude-haiku-4-5":{"inputTokens":400,"cacheReadInputTokens":2000000,"cacheCreationInputTokens":%d,"outputTokens":5000,"costUSD":0.3}},"total_cost_usd":0.8}`
)

// Session totals (2.1.332): the turn's proven tokens belong on the main
// model's row, not on the larger sub-agent model's.
func TestProvenTokensStayOnTheMainThreadModel(t *testing.T) {
	r := replayLines(false, fmt.Sprintf(subAgentInit, "2.1.332"), subAgentMain1, subAgentNotice, subAgentMain2,
		fmt.Sprintf(subAgentSide, 60000), fmt.Sprintf(subAgentResultFm, 20, 80000, 3000, 900, 60000))
	main, aux := usageOf(t, r, "claude-sonnet-4-6"), usageOf(t, r, "claude-haiku-4-5")
	want := TurnTokens{UncachedInput: 5, CacheRead: 50000, CacheWrite: 1000, Output: 300}
	if r.UsageUnverified || main.Turn == nil || *main.Turn != want || aux.Turn != nil {
		t.Fatalf("proven tokens must be the main model's: unverified=%v main=%+v aux=%+v", r.UsageUnverified, main.Turn, aux.Turn)
	}
	if main.PeakContext == nil || *main.PeakContext != 30403 || aux.PeakContext != nil {
		t.Fatalf("peak context is the main thread's: main=%v aux=%v", main.PeakContext, aux.PeakContext)
	}
}

// A fresh 2.1.59 process: the main model's report covers its requests plus a
// compaction. A larger sub-agent model that does not cover them must not hide
// that, or the turn's whole report is dropped as unverified.
func TestFreshInvocationIsJudgedOnTheMainThreadModel(t *testing.T) {
	r := replayLines(true, fmt.Sprintf(subAgentInit, "2.1.59"), subAgentMain1, subAgentMain2,
		fmt.Sprintf(subAgentSide, 500), fmt.Sprintf(subAgentResultFm, 8, 50000, 150000, 4000, 500))
	if r.UsageUnverified || len(r.Usage) != 2 {
		t.Fatalf("the invocation's report is the turn's: %+v", r)
	}
	for _, u := range r.Usage {
		if u.Partial || u.SessionCumulative || u.Turn != nil || u.CostUSDEstimate == nil {
			t.Fatalf("%s must carry the invocation's counters and cost: %+v", u.Model, u)
		}
	}
}
