package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestFakeClaudeProcess is the stand-in harness the tests below launch: the test
// binary re-executed with AE_FAKE_CLAUDE set. It speaks the stream-json protocol
// of a persistent session, or answers one prompt and exits when started the
// per-turn way. It exercises the transport; it says nothing about the real CLI.
func TestFakeClaudeProcess(t *testing.T) {
	if os.Getenv("AE_FAKE_CLAUDE") != "1" {
		t.Skip("stand-in harness, started by the tests below")
	}
	args := strings.Join(os.Args, " ")
	persistent := strings.Contains(args, "--input-format stream-json")
	out := func(v map[string]any) {
		data, _ := json.Marshal(v)
		fmt.Println(string(data))
	}
	crashWithUsage := func() {
		for _, request := range []struct {
			id, model          string
			input, read, write int
		}{
			{"crash-1", "claude-sonnet-4-6", 2, 100, 10},
			{"crash-1", "claude-sonnet-4-6", 2, 100, 10}, // duplicate stream event
			{"crash-2", "claude-sonnet-4-6", 3, 200, 20},
		} {
			out(map[string]any{"type": "assistant", "session_id": "native-1", "message": map[string]any{
				"id": request.id, "model": request.model, "content": []any{}, "usage": map[string]any{
					"input_tokens": request.input, "cache_read_input_tokens": request.read,
					"cache_creation_input_tokens": request.write, "output_tokens": 7,
				},
			}})
		}
		os.Exit(3)
	}
	reply := func(turn int, prompt string) {
		text := fmt.Sprintf("turn=%d pid=%d persistent=%v budget=%v resume=%v append=%v token=%s",
			turn, os.Getpid(), persistent, strings.Contains(args, "--max-budget-usd"),
			strings.Contains(args, "--resume"), strings.Count(args, "--append-system-prompt"), os.Getenv("AE_TOKEN"))
		// SCOPED reports this turn's own requests; CUMULATIVE reports a total
		// over every turn of the process, as a process-scoped harness would.
		request := map[string]any{"input_tokens": 2, "cache_read_input_tokens": 100, "cache_creation_input_tokens": 10, "output_tokens": 1}
		result := map[string]any{"input_tokens": 3, "output_tokens": 4}
		var models map[string]any
		if strings.HasPrefix(prompt, "INVOCATION") {
			// A Claude Code 2.1.59 process: modelUsage totals every turn the
			// process ran, including work the stream does not show (one
			// uncached and 500 cache-write tokens a turn) and an auxiliary model.
			out(map[string]any{"type": "system", "subtype": "init", "session_id": "native-1", "claude_code_version": "2.1.59"})
			result = map[string]any{"input_tokens": 4, "cache_read_input_tokens": 200, "cache_creation_input_tokens": 20, "output_tokens": 9}
			models = map[string]any{
				"claude-sonnet-4-6": map[string]any{"inputTokens": 5 * turn, "outputTokens": 12 * turn,
					"cacheReadInputTokens": 200 * turn, "cacheCreationInputTokens": 520 * turn, "costUSD": 0.02 * float64(turn)},
				"claude-haiku-4-5": map[string]any{"inputTokens": 50 * turn, "outputTokens": 5 * turn,
					"cacheReadInputTokens": 0, "cacheCreationInputTokens": 0, "costUSD": 0.001 * float64(turn)},
			}
			for _, id := range []string{"m1", "m1", "m2"} {
				out(map[string]any{"type": "assistant", "session_id": "native-1", "parent_tool_use_id": nil,
					"message": map[string]any{"id": fmt.Sprintf("%s-%d", id, turn), "content": []any{}, "usage": request}})
			}
		} else if scale := map[bool]int{true: turn, false: 1}[strings.HasPrefix(prompt, "CUMULATIVE")]; strings.HasPrefix(prompt, "SCOPED") || strings.HasPrefix(prompt, "CUMULATIVE") {
			result = map[string]any{"input_tokens": 4 * scale, "cache_read_input_tokens": 200 * scale, "cache_creation_input_tokens": 20 * scale, "output_tokens": 9}
			models = map[string]any{"claude-sonnet-4-6": map[string]any{"inputTokens": 4 * scale, "outputTokens": 9,
				"cacheReadInputTokens": 200 * scale, "cacheCreationInputTokens": 20 * scale, "costUSD": 0.01}}
			for _, id := range []string{"m1", "m1", "m2"} { // one message streams as several events
				out(map[string]any{"type": "assistant", "session_id": "native-1", "parent_tool_use_id": nil,
					"message": map[string]any{"id": fmt.Sprintf("%s-%d", id, turn), "content": []any{}, "usage": request}})
			}
		} else {
			out(map[string]any{"type": "assistant", "session_id": "native-1", "message": map[string]any{"id": "m", "content": []any{}}})
		}
		event := map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": text, "session_id": "native-1",
			"usage": result, "total_cost_usd": 0.01}
		if models != nil {
			event["modelUsage"] = models
		}
		out(event)
	}
	if !persistent {
		prompt, _ := bufio.NewReader(os.Stdin).ReadString(0)
		if strings.HasPrefix(prompt, "CRASH_WITH_USAGE") {
			crashWithUsage()
		}
		if file, ending, ok := strings.Cut(strings.TrimPrefix(prompt, "CONTINUED "), " "); ok && strings.HasPrefix(prompt, "CONTINUED ") {
			continuedTurn(file, ending)
		}
		reply(1, prompt)
		os.Exit(0)
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	turn := 0
	for sc.Scan() {
		var m struct {
			Type    string `json:"type"`
			Request struct {
				Subtype string `json:"subtype"`
			} `json:"request"`
			Message struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.Type == "control_request" {
			if os.Getenv("AE_STUBBORN") != "1" && m.Request.Subtype == "interrupt" {
				out(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true,
					"result": "interrupted", "session_id": "native-1"})
			}
			continue
		}
		if m.Type != "user" || len(m.Message.Content) == 0 {
			continue
		}
		turn++
		prompt := m.Message.Content[0].Text
		switch {
		case strings.HasPrefix(prompt, "CRASH_WITH_USAGE"):
			crashWithUsage()
		case strings.HasPrefix(prompt, "CRASH_MIDTURN"):
			out(map[string]any{"type": "assistant", "session_id": "native-1", "message": map[string]any{"id": "m", "content": []any{}}})
			os.Exit(3)
		case strings.HasPrefix(prompt, "SILENT"):
			continue
		}
		reply(turn, prompt)
		if strings.HasPrefix(prompt, "DIE_AFTER") {
			os.Exit(0)
		}
	}
}

// continuedTurn plays a recorded turn that reports several results. "complete"
// plays all of it, "fail" exits with an error after it, and "crash" and "hang"
// stop before the last result.
func continuedTurn(file, ending string) {
	data, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(9)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if ending == "crash" || ending == "hang" {
		lines = lines[:len(lines)-1]
	}
	fmt.Println(strings.Join(lines, "\n"))
	switch ending {
	case "complete":
		os.Exit(0)
	case "hang":
		time.Sleep(time.Minute)
	}
	os.Exit(3)
}

type sessionHarness struct {
	t        *testing.T
	binary   string
	released []string
	mu       sync.Mutex
	pool     *PersistentClaude
	workdir  string
}

func newSessionHarness(t *testing.T, stubborn bool) *sessionHarness {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "claude")
	body := fmt.Sprintf("#!/bin/sh\nexec env AE_FAKE_CLAUDE=1 AE_STUBBORN=%d '%s' -test.run='^TestFakeClaudeProcess$' -- \"$@\"\n",
		map[bool]int{false: 0, true: 1}[stubborn], exe)
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	h := &sessionHarness{t: t, binary: script, workdir: t.TempDir()}
	h.pool = &PersistentClaude{
		Credential: func(string) (string, error) { return "aes_testcredential", nil },
		Release: func(id string) {
			h.mu.Lock()
			h.released = append(h.released, id)
			h.mu.Unlock()
		},
		Grace: 300 * time.Millisecond,
	}
	t.Cleanup(h.pool.Close)
	return h
}

func (h *sessionHarness) spec(prompt string) TurnSpec {
	return TurnSpec{
		Binary: Binary{Kind: Claude, Path: h.binary, Version: "fake"}, Workdir: h.workdir, SessionID: "ses_1",
		Prompt: prompt, NewSessionID: "00000000-0000-4000-8000-000000000001", MCPURL: "http://127.0.0.1:41001/mcp",
		Token: "aet_perturn", MaxBudgetUSD: 1,
	}
}

func (h *sessionHarness) releases() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.released)
}

func pidOf(t *testing.T, r TurnResult) string {
	t.Helper()
	for _, f := range strings.Fields(r.FinalText) {
		if strings.HasPrefix(f, "pid=") {
			return f
		}
	}
	t.Fatalf("no pid in %q", r.FinalText)
	return ""
}

func TestPersistentSessionKeepsOneProcessAcrossTurns(t *testing.T) {
	h := newSessionHarness(t, false)
	var seqs []int
	emit := func(e Event) { seqs = append(seqs, e.Seq) }
	first, err := h.pool.Run(context.Background(), h.spec("first"), emit)
	if err != nil || first.Transport != TransportPersistent || first.NativeError != "" {
		t.Fatalf("first turn: %+v %v", first, err)
	}
	second, err := h.pool.Run(context.Background(), h.spec("second"), emit)
	if err != nil || second.Transport != TransportPersistent {
		t.Fatalf("second turn: %+v %v", second, err)
	}
	if pidOf(t, first) != pidOf(t, second) || !strings.Contains(second.FinalText, "turn=2") {
		t.Fatalf("both turns must reach one process: %q / %q", first.FinalText, second.FinalText)
	}
	if got := fmt.Sprint(seqs); got != "[1 2 1 2]" {
		t.Fatalf("event sequence restarts for each turn, so each turn's evidence stands alone: %s", got)
	}
	if !first.UsageUnverified || first.Usage == nil {
		t.Fatalf("persistent usage must be reported with unknown scope: %+v", first)
	}
	for _, r := range []TurnResult{first, second} {
		if !strings.Contains(r.FinalText, "persistent=true") || !strings.Contains(r.FinalText, "budget=false") {
			t.Fatalf("a persistent process takes no per-invocation budget cap: %q", r.FinalText)
		}
		if strings.Contains(r.FinalText, "aes_testcredential") || !strings.Contains(r.FinalText, "token=[REDACTED]") {
			t.Fatalf("the process credential must be redacted from every event and result: %q", r.FinalText)
		}
	}
	if h.pool.Live() != 1 || h.releases() != 0 {
		t.Fatalf("live=%d releases=%d", h.pool.Live(), h.releases())
	}
	h.pool.Evict("ses_1")
	if h.pool.Live() != 0 || h.releases() != 1 {
		t.Fatalf("evicting must stop the process and revoke its credential: live=%d releases=%d", h.pool.Live(), h.releases())
	}
}

func TestPersistentSessionFallsBackWhenItCannotStart(t *testing.T) {
	h := newSessionHarness(t, false)
	h.pool.Credential = func(string) (string, error) { return "", errors.New("no credential") }
	result, err := h.pool.Run(context.Background(), h.spec("only"), nil)
	if err != nil || result.Transport != TransportFallback || result.FallbackReason != "start_failed" {
		t.Fatalf("a persistent failure must degrade to the per-turn path: %+v %v", result, err)
	}
	if !strings.Contains(result.FinalText, "persistent=false") || !strings.Contains(result.FinalText, "budget=true") {
		t.Fatalf("the fallback is the ordinary per-turn adapter, budget cap included: %q", result.FinalText)
	}
	none := h.spec("no identity")
	none.SessionID = ""
	if r, err := h.pool.Run(context.Background(), none, nil); err != nil || r.FallbackReason != "no_session_identity" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestPersistentSessionCrashMidTurnFailsTheTurnAndNextTurnResumes(t *testing.T) {
	h := newSessionHarness(t, false)
	if _, err := h.pool.Run(context.Background(), h.spec("warm"), nil); err != nil {
		t.Fatal(err)
	}
	crashed, err := h.pool.Run(context.Background(), h.spec("CRASH_MIDTURN"), nil)
	if !errors.Is(err, ErrSessionLost) || crashed.ExitCode != 3 {
		t.Fatalf("a crash with work in flight must fail the turn, not replay it: %+v %v", crashed, err)
	}
	if len(crashed.Usage) != 0 {
		t.Fatalf("a crash without request counters must not invent usage: %+v", crashed.Usage)
	}
	if h.pool.Live() != 0 || h.releases() != 1 {
		t.Fatalf("a dead process must be evicted and its credential revoked: live=%d releases=%d", h.pool.Live(), h.releases())
	}
	next := h.spec("after the crash")
	next.NativeSessionID, next.NewSessionID = "native-1", ""
	result, err := h.pool.Run(context.Background(), next, nil)
	if err != nil || result.Transport != TransportPersistent || !strings.Contains(result.FinalText, "resume=true") {
		t.Fatalf("the next turn resumes the native session in a new process: %+v %v", result, err)
	}
}

func TestPersistentClaudeCrashKeepsObservedRequests(t *testing.T) {
	h := newSessionHarness(t, false)
	if warm, err := h.pool.Run(context.Background(), h.spec("SCOPED warm"), nil); err != nil || len(warm.Usage) != 1 {
		t.Fatalf("warm persistent session: result=%+v err=%v", warm, err)
	}
	result, err := h.pool.Run(context.Background(), h.spec("CRASH_WITH_USAGE"), nil)
	if !errors.Is(err, ErrSessionLost) || result.ExitCode != 3 || !result.ProcessReused {
		t.Fatalf("crashed turn: result=%+v err=%v", result, err)
	}
	assertCrashUsage(t, result)
}

// #125: a process started for the turn by Claude Code 2.1.59 reports the turn's
// whole usage, including requests the stream did not show, and is charged it.
// The same process's next turn reports a total over both turns: it is not
// taken as the second turn's, which keeps only its proven tokens.
func TestPersistentClaudeChargesOnlyAFreshInvocationsTotals(t *testing.T) {
	h := newSessionHarness(t, false)
	first, err := h.pool.Run(context.Background(), h.spec("INVOCATION first"), nil)
	if err != nil || first.ProcessReused {
		t.Fatalf("first turn: result=%+v err=%v", first, err)
	}
	assertInvocationUsage(t, first)
	second, err := h.pool.Run(context.Background(), h.spec("INVOCATION second"), nil)
	if err != nil || !second.ProcessReused || second.UsageUnverified {
		t.Fatalf("second turn: result=%+v err=%v", second, err)
	}
	main := usageOf(t, second, "claude-sonnet-4-6")
	want := TurnTokens{UncachedInput: 4, CacheRead: 200, CacheWrite: 20, Output: 9}
	if !main.SessionCumulative || main.Turn == nil || *main.Turn != want {
		t.Fatalf("a reused process's totals are not the turn's; only its proven tokens are: %+v turn=%+v", main, main.Turn)
	}
}

func assertInvocationUsage(t *testing.T, result TurnResult) {
	t.Helper()
	if result.UsageUnverified || len(result.Usage) != 2 {
		t.Fatalf("the invocation's report is the turn's: %+v", result)
	}
	for _, c := range []struct {
		model                      string
		input, read, write, output int64
		cost                       float64
	}{
		{"claude-haiku-4-5", 50, 0, 0, 5, 0.001},
		{"claude-sonnet-4-6", 5, 200, 520, 12, 0.02},
	} {
		u := usageOf(t, result, c.model)
		if u.Partial || u.SessionCumulative || u.Turn != nil || *u.UncachedInput != c.input || *u.CacheRead != c.read ||
			*u.CacheWrite != c.write || *u.Output != c.output || u.CostUSDEstimate == nil || *u.CostUSDEstimate != c.cost {
			t.Fatalf("%s must carry the invocation's counters and cost: %+v", c.model, u)
		}
	}
}

func assertCrashUsage(t *testing.T, result TurnResult) {
	t.Helper()
	if result.Interrupted || result.UsageUnverified || len(result.Usage) != 1 {
		t.Fatalf("observed crash usage must be retained as one verified partial row: %+v", result)
	}
	u := result.Usage[0]
	if u.Model != "claude-sonnet-4-6" || !u.Partial || u.SessionCumulative || u.Turn != nil ||
		u.UncachedInput == nil || *u.UncachedInput != 5 || u.CacheRead == nil || *u.CacheRead != 300 ||
		u.CacheWrite == nil || *u.CacheWrite != 30 || u.Output != nil || u.CostUSDEstimate != nil {
		t.Fatalf("crash usage must be a deduplicated input lower bound with unknown output and cost: %+v", u)
	}
}

func TestPersistentSessionDeadBetweenTurnsReplaysOnThePerTurnPath(t *testing.T) {
	h := newSessionHarness(t, false)
	first, err := h.pool.Run(context.Background(), h.spec("DIE_AFTER"), nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		s, ok := h.pool.pools().current("ses_1")
		if !ok || !s.alive() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("process did not exit")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The dead process is replaced before the turn is sent, so the prompt reaches
	// exactly one process: nothing was delivered twice.
	next := h.spec("hello again")
	next.NativeSessionID, next.NewSessionID = "native-1", ""
	result, err := h.pool.Run(context.Background(), next, nil)
	if err != nil || result.Transport != TransportPersistent || pidOf(t, result) == pidOf(t, first) {
		t.Fatalf("%+v %v", result, err)
	}
}

func TestPersistentSessionInterruptKeepsTheProcessWhenTheHarnessAnswers(t *testing.T) {
	h := newSessionHarness(t, false)
	warm, err := h.pool.Run(context.Background(), h.spec("warm"), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	stopped, err := h.pool.Run(ctx, h.spec("SILENT"), nil)
	if err != nil || !stopped.Interrupted {
		t.Fatalf("a cancelled turn is reported as interrupted: %+v %v", stopped, err)
	}
	again, err := h.pool.Run(context.Background(), h.spec("back"), nil)
	if err != nil || pidOf(t, again) != pidOf(t, warm) {
		t.Fatalf("an answered interrupt leaves the session usable: %+v %v", again, err)
	}
}

func TestPersistentSessionKillsAHarnessThatIgnoresTheInterrupt(t *testing.T) {
	h := newSessionHarness(t, true)
	warm, err := h.pool.Run(context.Background(), h.spec("warm"), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	stopped, err := h.pool.Run(ctx, h.spec("SILENT"), nil)
	if err != nil || !stopped.Interrupted {
		t.Fatalf("%+v %v", stopped, err)
	}
	if time.Since(started) > 5*time.Second {
		t.Fatal("the grace period must bound how long a stubborn process is waited for")
	}
	if h.pool.Live() != 0 || h.releases() != 1 {
		t.Fatalf("a killed process is evicted: live=%d releases=%d", h.pool.Live(), h.releases())
	}
	next := h.spec("fresh")
	next.NativeSessionID, next.NewSessionID = "native-1", ""
	result, err := h.pool.Run(context.Background(), next, nil)
	if err != nil || pidOf(t, result) == pidOf(t, warm) {
		t.Fatalf("a new process continues the session: %+v %v", result, err)
	}
}

func TestPersistentSessionStopsWhenIdle(t *testing.T) {
	h := newSessionHarness(t, false)
	h.pool.Idle = 150 * time.Millisecond
	if _, err := h.pool.Run(context.Background(), h.spec("one"), nil); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for h.pool.Live() != 0 || h.releases() != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("an idle session must stop its process and revoke its credential: live=%d releases=%d", h.pool.Live(), h.releases())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestPersistentSessionRestartsWhenTheLaunchConfigurationChanges(t *testing.T) {
	h := newSessionHarness(t, false)
	spec := h.spec("a")
	first, err := h.pool.Run(context.Background(), spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	changed := spec
	changed.Prompt, changed.Model = "b", "opus"
	changed.NativeSessionID, changed.NewSessionID = "native-1", ""
	second, err := h.pool.Run(context.Background(), changed, nil)
	if err != nil || pidOf(t, second) == pidOf(t, first) {
		t.Fatalf("a different model needs a different process: %+v %v", second, err)
	}
}
