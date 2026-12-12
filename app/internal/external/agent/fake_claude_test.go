package agent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestFakeClaudeProcess is the stand-in harness the per-turn Claude tests
// launch: the test binary re-executed with AE_FAKE_CLAUDE set. It answers the
// prompt it reads from standard input and exits. It exercises the adapter; it
// says nothing about the real CLI.
func TestFakeClaudeProcess(t *testing.T) {
	if os.Getenv("AE_FAKE_CLAUDE") != "1" {
		t.Skip("stand-in harness, started by the tests below")
	}
	args := strings.Join(os.Args, " ")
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
		text := fmt.Sprintf("turn=%d pid=%d budget=%v resume=%v append=%v token=%s",
			turn, os.Getpid(), strings.Contains(args, "--max-budget-usd"),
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

// fakeClaude launches the stand-in harness as a per-turn Claude binary.
type fakeClaude struct {
	binary  string
	workdir string
}

func newFakeClaude(t *testing.T) *fakeClaude {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "claude")
	body := fmt.Sprintf("#!/bin/sh\nexec env AE_FAKE_CLAUDE=1 '%s' -test.run='^TestFakeClaudeProcess$' -- \"$@\"\n", exe)
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return &fakeClaude{binary: script, workdir: t.TempDir()}
}

func (h *fakeClaude) spec(prompt string) TurnSpec {
	return TurnSpec{
		Binary: Binary{Kind: Claude, Path: h.binary, Version: "fake"}, Workdir: h.workdir, SessionID: "ses_1",
		Prompt: prompt, NewSessionID: "00000000-0000-4000-8000-000000000001", MCPURL: "http://127.0.0.1:41001/mcp",
		Token: "aet_perturn", MaxBudgetUSD: 1,
	}
}

func assertInvocationUsage(t *testing.T, result TurnResult) {
	t.Helper()
	if len(result.Usage) != 2 {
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
	if result.Interrupted || len(result.Usage) != 1 {
		t.Fatalf("observed crash usage must be retained as one partial row: %+v", result)
	}
	u := result.Usage[0]
	if u.Model != "claude-sonnet-4-6" || !u.Partial || u.SessionCumulative || u.Turn != nil ||
		u.UncachedInput == nil || *u.UncachedInput != 5 || u.CacheRead == nil || *u.CacheRead != 300 ||
		u.CacheWrite == nil || *u.CacheWrite != 30 || u.Output != nil || u.CostUSDEstimate != nil {
		t.Fatalf("crash usage must be a deduplicated input lower bound with unknown output and cost: %+v", u)
	}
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
