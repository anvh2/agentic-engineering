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
