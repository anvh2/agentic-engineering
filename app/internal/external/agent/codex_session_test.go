package agent

import (
	"bufio"
	"context"
	"encoding/json"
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
				ThreadID string `json:"threadId"`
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
			write(map[string]any{"id": request.ID, "result": map[string]any{"thread": map[string]any{"id": thread}, "model": "gpt-test"}})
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
	var observed []string
	first, err := pool.Run(t.Context(), spec, func(event Event) {
		if model, ok := ObservedModel(event); ok {
			observed = append(observed, model)
		}
	})
	if err != nil || first.Transport != TransportPersistent || first.NativeSessionID != "thread-1" || first.NativeError != "" {
		t.Fatalf("first turn: %+v %v", first, err)
	}
	if len(observed) != 1 || observed[0] != "gpt-test" {
		t.Fatalf("app-server model response not observed: %v", observed)
	}
	spec.NativeSessionID, spec.Prompt = first.NativeSessionID, "second"
	second, err := pool.Run(t.Context(), spec, nil)
	if err != nil || second.Transport != TransportPersistent || !strings.Contains(second.FinalText, "turn=2") {
		t.Fatalf("second turn: %+v %v", second, err)
	}
	if pidOf(t, first) != pidOf(t, second) || pool.Live() != 1 {
		t.Fatalf("turns did not share one process: %q / %q", first.FinalText, second.FinalText)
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
