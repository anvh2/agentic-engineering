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
	"testing"
	"time"
)

// TestFakeCodexAppServer is a protocol simulator. It makes no model calls.
func TestFakeCodexAppServer(t *testing.T) {
	if os.Getenv("AE_FAKE_CODEX_APP_SERVER") != "1" {
		t.Skip("protocol simulator child")
	}
	write := func(v any) {
		data, _ := json.Marshal(v)
		fmt.Println(string(data))
	}
	thread, turn := "thread-1", 0
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				ThreadID string            `json:"threadId"`
				Config   map[string]string `json:"config"`
				Input    []struct {
					Text string `json:"text"`
				} `json:"input"`
			} `json:"params"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil || request.ID == 0 {
			continue
		}
		switch request.Method {
		case "initialize":
			write(map[string]any{"id": request.ID, "result": map[string]any{"userAgent": "fake"}})
		case "thread/start", "thread/resume":
			effort := request.Params.Config["model_reasoning_effort"]
			if effort == "" {
				effort = "medium"
			}
			write(map[string]any{"id": request.ID, "result": map[string]any{"thread": map[string]any{"id": thread}, "model": "gpt-test", "reasoningEffort": effort}})
		case "turn/start":
			turn++
			id := fmt.Sprintf("turn-%d", turn)
			prompt := ""
			if len(request.Params.Input) > 0 {
				prompt = request.Params.Input[0].Text
			}
			write(map[string]any{"id": request.ID, "result": map[string]any{"turn": map[string]any{"id": id}}})
			if prompt == "CRASH_MID" {
				os.Exit(3)
			}
			if prompt == "SILENT" {
				continue
			}
			if prompt == "PARTIAL_SILENT" || prompt == "PARTIAL_CRASH" { // some requests, then no terminal report
				write(map[string]any{"method": "thread/tokenUsage/updated", "params": map[string]any{"threadId": thread, "turnId": id,
					"tokenUsage": map[string]any{"total": map[string]any{"inputTokens": 100, "cachedInputTokens": 40, "outputTokens": 7, "reasoningOutputTokens": 2},
						"last": map[string]any{"inputTokens": 100, "cachedInputTokens": 40, "outputTokens": 7, "reasoningOutputTokens": 2}}}})
				if prompt == "PARTIAL_CRASH" {
					os.Exit(3)
				}
				continue
			}
			if prompt == "FAILED" {
				write(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": thread, "turn": map[string]any{"id": id, "status": "failed"}}})
				continue
			}
			write(map[string]any{"method": "item/completed", "params": map[string]any{"threadId": thread, "turnId": id,
				"item": map[string]any{"id": "item", "type": "agentMessage", "text": fmt.Sprintf("turn=%d pid=%d token=%s", turn, os.Getpid(), os.Getenv(TokenEnv))}}})
			write(map[string]any{"method": "thread/tokenUsage/updated", "params": map[string]any{"threadId": thread, "turnId": id,
				"tokenUsage": map[string]any{"total": map[string]any{"inputTokens": turn * 10, "cachedInputTokens": turn * 2, "outputTokens": turn * 3, "reasoningOutputTokens": turn},
					"last": map[string]any{"inputTokens": 10, "cachedInputTokens": 2, "outputTokens": 3, "reasoningOutputTokens": 1}}}})
			write(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": thread, "turn": map[string]any{"id": id, "status": "completed"}}})
			if prompt == "DIE_AFTER" {
				os.Exit(0)
			}
		case "turn/interrupt":
			write(map[string]any{"id": request.ID, "result": map[string]any{}})
			write(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": thread, "turn": map[string]any{"id": fmt.Sprintf("turn-%d", turn), "status": "interrupted"}}})
		}
	}
}

func fakeCodexSession(t *testing.T) (*PersistentCodex, TurnSpec) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "codex")
	script := fmt.Sprintf("#!/bin/sh\nexec env AE_FAKE_CODEX_APP_SERVER=1 '%s' -test.run='^TestFakeCodexAppServer$' -- \"$@\"\n", exe)
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	pool := &PersistentCodex{Credential: func(string) (string, error) { return "aes_codexcredential", nil }, Grace: 300 * time.Millisecond}
	t.Cleanup(pool.Close)
	return pool, TurnSpec{Binary: Binary{Kind: Codex, Path: path, Version: "fake"}, Workdir: t.TempDir(),
		MCPURL: "http://127.0.0.1:41001/mcp", Token: "aet_perturn", SessionID: "session-1", Prompt: "first"}
}

func TestPersistentCodexReusesProcessAndDerivesTurnUsage(t *testing.T) {
	pool, spec := fakeCodexSession(t)
	var observed, efforts []string
	first, err := pool.Run(t.Context(), spec, func(event Event) {
		if model, ok := ObservedModel(event); ok {
			observed = append(observed, model)
		}
		if effort, ok := ObservedEffort(event); ok {
			efforts = append(efforts, effort)
		}
	})
	if err != nil || first.Transport != TransportPersistent || first.NativeSessionID != "thread-1" || first.NativeError != "" {
		t.Fatalf("first turn: %+v %v", first, err)
	}
	if len(observed) != 1 || observed[0] != "gpt-test" {
		t.Fatalf("app-server model response not observed: %v", observed)
	}
	if len(efforts) != 1 || efforts[0] != "medium" {
		t.Fatalf("app-server effort response not observed: %v", efforts)
	}
	spec.NativeSessionID, spec.Prompt = first.NativeSessionID, "second"
	second, err := pool.Run(t.Context(), spec, nil)
	if err != nil || second.Transport != TransportPersistent || !strings.Contains(second.FinalText, "turn=2") {
		t.Fatalf("second turn: %+v %v", second, err)
	}
	if pidOf(t, first) != pidOf(t, second) || pool.Live() != 1 {
		t.Fatalf("turns did not share one process: %q / %q", first.FinalText, second.FinalText)
	}
	if first.ProcessReused || !second.ProcessReused {
		t.Fatalf("the route must say STARTED then REUSED: %v %v", first.ProcessReused, second.ProcessReused)
	}
	for _, result := range []TurnResult{first, second} {
		// AEP-08 Attempt 2 stored Codex usage with no model although the
		// app-server reported one for the thread.
		if result.Usage[0].Model != "gpt-test" {
			t.Fatalf("usage must name the model the app-server reported: %q", result.Usage[0].Model)
		}
	}
	for _, result := range []TurnResult{first, second} {
		if result.UsageUnverified || len(result.Usage) != 1 || result.Usage[0].SessionCumulative ||
			*result.Usage[0].UncachedInput != 8 || *result.Usage[0].CacheRead != 2 || *result.Usage[0].Output != 3 {
			t.Fatalf("app-server usage must be one turn's delta: %+v", result)
		}
		if strings.Contains(result.FinalText, "aes_codexcredential") {
			t.Fatalf("session credential leaked: %q", result.FinalText)
		}
	}
}

func TestPersistentCodexCrashAndInterrupt(t *testing.T) {
	pool, spec := fakeCodexSession(t)
	first, err := pool.Run(t.Context(), spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	spec.NativeSessionID, spec.Prompt = first.NativeSessionID, "CRASH_MID"
	if crashed, err := pool.Run(t.Context(), spec, nil); err == nil || crashed.Transport != TransportPersistent {
		t.Fatalf("mid-turn crash must not replay work: %+v %v", crashed, err)
	}
	if pool.Live() != 0 {
		t.Fatal("crashed process retained")
	}
	spec.Prompt = "resumed"
	resumed, err := pool.Run(t.Context(), spec, nil)
	if err != nil || resumed.NativeSessionID != first.NativeSessionID {
		t.Fatalf("resume after crash: %+v %v", resumed, err)
	}
	spec.Prompt = "SILENT"
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	stopped, err := pool.Run(ctx, spec, nil)
	if err != nil || !stopped.Interrupted {
		t.Fatalf("interrupt must stop the turn: %+v %v", stopped, err)
	}
}

func TestPersistentCodexFailedTurnIsNotSuccess(t *testing.T) {
	pool, spec := fakeCodexSession(t)
	spec.Prompt = "FAILED"
	result, err := pool.Run(t.Context(), spec, nil)
	if err != nil || result.Transport != TransportPersistent || result.NativeError != "Codex turn failed" || len(result.Usage) != 0 {
		t.Fatalf("failed app-server turn must remain failed with unavailable usage: %+v %v", result, err)
	}
}

func TestPersistentCodexReportsConfiguredEffort(t *testing.T) {
	pool, spec := fakeCodexSession(t)
	spec.Effort = "high"
	var observed string
	_, err := pool.Run(t.Context(), spec, func(event Event) {
		if effort, ok := ObservedEffort(event); ok {
			observed = effort
		}
	})
	if err != nil || observed != "high" {
		t.Fatalf("effort response = %q, err = %v", observed, err)
	}
}

func TestCodexCacheWriteLeavesUncachedUnknown(t *testing.T) {
	usage, err := codexUsage(json.RawMessage(`{"input_tokens":100,"cached_input_tokens":60,"cache_write_input_tokens":10}`))
	if err != nil || usage.UncachedInput != nil {
		t.Fatalf("per-turn exec usage: %+v %v", usage, err)
	}
	app := codexAppUsage{}
	if !app.add(codexAppCounters{Input: 100, Cached: 60, CacheWrite: 10}, codexAppCounters{Input: 100, Cached: 60, CacheWrite: 10}) {
		t.Fatal("valid app-server counters rejected")
	}
	usage, ok := app.result()
	if !ok || usage.UncachedInput != nil {
		t.Fatalf("app-server usage: %+v", usage)
	}
}

// A notification that lacks the identity the app-server schema requires, or
// that names an earlier turn, is never attributed to the turn in flight.
func TestCodexTurnStateRequiresNotificationIdentity(t *testing.T) {
	var events []Event
	state := newCodexTurnState("thread-1", func(e Event) { events = append(events, e) })
	state.setTurnID("turn-2")
	message := func(method string, params map[string]any) codexRPC {
		raw, _ := json.Marshal(params)
		return codexRPC{Method: method, Params: raw}
	}
	agentItem := map[string]any{"id": "i", "type": "agentMessage", "text": "late"}
	usage := map[string]any{"total": map[string]any{"inputTokens": 10, "outputTokens": 1}, "last": map[string]any{"inputTokens": 10, "outputTokens": 1}}
	state.observe(message("item/completed", map[string]any{"threadId": "thread-1", "item": agentItem}))
	state.observe(message("item/completed", map[string]any{"threadId": "thread-1", "turnId": "turn-1", "item": agentItem}))
	state.observe(message("item/completed", map[string]any{"turnId": "turn-2", "item": agentItem}))
	state.observe(message("thread/tokenUsage/updated", map[string]any{"threadId": "thread-1", "tokenUsage": usage}))
	state.observe(message("turn/completed", map[string]any{"threadId": "thread-1", "turn": map[string]any{"id": "turn-1", "status": "completed"}}))
	if got := state.snapshot(); got.FinalText != "" || got.Usage != nil || state.completed || len(events) != 0 {
		t.Fatalf("unattributable notifications accepted: %+v events=%d", got, len(events))
	}
	state.observe(message("thread/compacted", map[string]any{"threadId": "thread-1", "turnId": "turn-2"}))
	state.observe(message("item/completed", map[string]any{"threadId": "thread-1", "turnId": "turn-2", "item": map[string]any{"id": "j", "type": "agentMessage", "text": "current"}}))
	state.observe(message("thread/tokenUsage/updated", map[string]any{"threadId": "thread-1", "turnId": "turn-2", "tokenUsage": usage}))
	state.observe(message("turn/completed", map[string]any{"threadId": "thread-1", "turn": map[string]any{"id": "turn-2", "status": "completed"}}))
	got := state.snapshot()
	if got.FinalText != "current" || len(got.Usage) != 1 || !state.completed {
		t.Fatalf("current turn notifications: %+v", got)
	}
	if _, ok := ObservedCompaction(events[0]); !ok {
		t.Fatalf("native compaction not normalized: %+v", events)
	}
}

// #125: an interrupted app-server turn keeps the turn usage derived from the
// requests it observed. Requests after the last update are missing, so the
// usage is marked partial: a lower bound of the turn.
func TestPersistentCodexInterruptedTurnKeepsPartialUsage(t *testing.T) {
	pool, spec := fakeCodexSession(t)
	spec.Prompt = "PARTIAL_SILENT"
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	stopped, err := pool.Run(ctx, spec, nil)
	if err != nil || !stopped.Interrupted || len(stopped.Usage) != 1 {
		t.Fatalf("interrupted turn: %+v %v", stopped, err)
	}
	if u := stopped.Usage[0]; !u.Partial || u.SessionCumulative || u.CacheRead == nil || *u.CacheRead != 40 {
		t.Fatalf("observed usage must be kept as partial turn usage: %+v", u)
	}

	pool, spec = fakeCodexSession(t)
	completed, err := pool.Run(t.Context(), spec, nil)
	if err != nil || len(completed.Usage) != 1 || completed.Usage[0].Partial {
		t.Fatalf("a completed turn's usage is not partial: %+v %v", completed, err)
	}
}

// #125, M0.1 audit: an app-server that dies mid-turn has reported only the
// requests before its last usage update. That usage is kept, as a lower bound
// marked partial, never as the turn's complete usage.
func TestPersistentCodexCrashKeepsPartialUsage(t *testing.T) {
	pool, spec := fakeCodexSession(t)
	spec.Prompt = "PARTIAL_CRASH"
	crashed, err := pool.Run(t.Context(), spec, nil)
	if !errors.Is(err, ErrSessionLost) || len(crashed.Usage) != 1 {
		t.Fatalf("crashed turn: %+v %v", crashed, err)
	}
	if u := crashed.Usage[0]; !u.Partial || u.SessionCumulative || u.CacheRead == nil || *u.CacheRead != 40 {
		t.Fatalf("observed usage must be kept as partial turn usage: %+v", u)
	}
}

// #148: a turn whose turn/completed arrived and whose process then exited is a
// completed turn, whichever of the two the wait observes first. The window is
// microseconds wide and was not reproduced empirically on the development
// machine (420 runs, with and without -race, on one CPU), so this is a guard
// for the classification, repeated to give a random choice a chance to show.
func TestPersistentCodexCompletedThenExitedIsNeverReportedLost(t *testing.T) {
	const runs = 20
	lost := 0
	for i := 0; i < runs; i++ {
		pool, spec := fakeCodexSession(t)
		spec.Prompt = "DIE_AFTER"
		result, err := pool.Run(t.Context(), spec, nil)
		if errors.Is(err, ErrSessionLost) {
			lost++
			continue
		}
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		if len(result.Usage) != 1 || result.Usage[0].Partial {
			t.Fatalf("run %d: a completed turn must keep complete usage: %+v", i, result.Usage)
		}
		if result.Interrupted || result.Transport != TransportPersistent {
			t.Fatalf("run %d: %+v", i, result)
		}
		// Once the exit is observed the process is never reused: the next turn
		// resumes the thread in a new one.
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if dead, ok := pool.pools().current(spec.SessionID); ok && !dead.alive() {
				break
			}
			time.Sleep(2 * time.Millisecond)
		}
		spec.Prompt, spec.NativeSessionID = "next", result.NativeSessionID
		next, err := pool.Run(t.Context(), spec, nil)
		if err != nil || next.ProcessReused || next.NativeSessionID != result.NativeSessionID {
			t.Fatalf("run %d: the next turn must resume in a new process: %+v %v", i, next, err)
		}
	}
	if lost != 0 {
		t.Fatalf("%d of %d completed turns were reported as a lost session", lost, runs)
	}
}
