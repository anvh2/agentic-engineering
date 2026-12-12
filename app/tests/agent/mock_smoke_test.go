package agent_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
)

// ─── Mock adapter contract ───────────────────────────────────────────────────

func TestMockAdapterKind(t *testing.T) {
	if agentmock.NewClaude().Kind() != agent.Claude {
		t.Fatal("Claude mock reports wrong kind")
	}
	if agentmock.NewCodex().Kind() != agent.Codex {
		t.Fatal("Codex mock reports wrong kind")
	}
}

func TestMockAdapterDefaultSuccessfulTurn(t *testing.T) {
	for _, mk := range []*agentmock.Adapter{agentmock.NewClaude(), agentmock.NewCodex()} {
		t.Run(string(mk.Kind()), func(t *testing.T) {
			spec := baseSpec(mk.Kind())
			var events []agent.Event
			result, err := mk.Run(context.Background(), spec, func(e agent.Event) { events = append(events, e) })
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.Interrupted {
				t.Fatal("default turn must not be interrupted")
			}
			if result.NativeSessionID == "" {
				t.Fatal("default turn must set a native session id")
			}
			if result.FinalText == "" {
				t.Fatal("default turn must produce final text")
			}
			if len(events) == 0 {
				t.Fatal("default turn must emit at least one event")
			}
			if mk.Calls() != 1 {
				t.Fatalf("calls: want 1, got %d", mk.Calls())
			}
		})
	}
}

// ─── Queue: success responses ────────────────────────────────────────────────

func TestMockAdapterQueueSuccessFIFO(t *testing.T) {
	mk := agentmock.NewCodex()
	mk.QueueSuccess(3, "sess-abc", "done")
	for i := range 3 {
		result, err := mk.Run(context.Background(), baseSpec(agent.Codex), nil)
		if err != nil {
			t.Fatalf("turn %d error: %v", i, err)
		}
		if result.NativeSessionID != "sess-abc" {
			t.Fatalf("turn %d: session mismatch: %s", i, result.NativeSessionID)
		}
	}
	if mk.Calls() != 3 {
		t.Fatalf("calls: want 3, got %d", mk.Calls())
	}
	// 4th call: queue exhausted → default fallback
	result, err := mk.Run(context.Background(), baseSpec(agent.Codex), nil)
	if err != nil || result.NativeSessionID == "" {
		t.Fatal("fallback after exhausted queue should succeed")
	}
}

// ─── Queue: error responses ──────────────────────────────────────────────────

func TestMockAdapterQueueError(t *testing.T) {
	mk := agentmock.NewClaude()
	want := errors.New("inference unavailable")
	mk.QueueError(want)
	_, err := mk.Run(context.Background(), baseSpec(agent.Claude), nil)
	if !errors.Is(err, want) {
		t.Fatalf("want %v, got %v", want, err)
	}
}

func TestMockAdapterQueueInterrupted(t *testing.T) {
	mk := agentmock.NewCodex()
	mk.QueueInterrupted()
	result, err := mk.Run(context.Background(), baseSpec(agent.Codex), nil)
	if err != nil {
		t.Fatalf("interrupted must not return error: %v", err)
	}
	if !result.Interrupted {
		t.Fatal("expected Interrupted=true")
	}
}

func TestMockAdapterQueueNativeError(t *testing.T) {
	mk := agentmock.NewClaude()
	mk.QueueNativeError("some provider error")
	result, err := mk.Run(context.Background(), baseSpec(agent.Claude), nil)
	if err != nil {
		t.Fatal("native error is a durable outcome, not a Go error")
	}
	if result.NativeError == "" {
		t.Fatal("NativeError should be populated")
	}
}

func TestMockAdapterQueueToolFailures(t *testing.T) {
	mk := agentmock.NewCodex()
	mk.QueueToolFailures("sess-fail", 2)
	result, err := mk.Run(context.Background(), baseSpec(agent.Codex), nil)
	if err != nil {
		t.Fatalf("tool failures are a durable outcome: %v", err)
	}
	if result.ToolFailures != 2 {
		t.Fatalf("ToolFailures: want 2, got %d", result.ToolFailures)
	}
	if result.NativeError != agent.ErrCollaborationUnavailable {
		t.Fatalf("NativeError: want %q, got %q", agent.ErrCollaborationUnavailable, result.NativeError)
	}
}

// ─── TurnSpec propagation ────────────────────────────────────────────────────

func TestMockAdapterRecordsSpec(t *testing.T) {
	mk := agentmock.NewClaude()
	spec := baseSpec(agent.Claude)
	spec.Prompt = "review this code"
	spec.NativeSessionID = "resume-session"
	spec.Token = "aet-secret"

	_, err := mk.Run(context.Background(), spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := mk.LastSpec()
	if got.Prompt != spec.Prompt {
		t.Fatalf("Prompt: want %q, got %q", spec.Prompt, got.Prompt)
	}
	if got.NativeSessionID != spec.NativeSessionID {
		t.Fatalf("NativeSessionID: want %q, got %q", spec.NativeSessionID, got.NativeSessionID)
	}
	if got.Token != spec.Token {
		t.Fatalf("Token: want %q, got %q", spec.Token, got.Token)
	}
}

func TestMockAdapterNewSessionIDPropagated(t *testing.T) {
	mk := agentmock.NewCodex()
	spec := baseSpec(agent.Codex)
	spec.NewSessionID = "00000000-0000-4000-8000-000000000042"
	mk.Queue(agentmock.Response{
		Result: agent.TurnResult{NativeSessionID: spec.NewSessionID, FinalText: "ok"},
	})
	result, err := mk.Run(context.Background(), spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.NativeSessionID != spec.NewSessionID {
		t.Fatalf("NativeSessionID not echoed: got %q", result.NativeSessionID)
	}
}

// ─── Context cancellation ────────────────────────────────────────────────────

func TestMockAdapterCancelledContextReturnsInterrupted(t *testing.T) {
	mk := agentmock.NewClaude()
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already cancelled
	result, err := mk.Run(ctx, baseSpec(agent.Claude), nil)
	if err != nil {
		t.Fatalf("cancelled context must not return error: %v", err)
	}
	if !result.Interrupted {
		t.Fatal("cancelled context must set Interrupted=true")
	}
}

// ─── Event routing ───────────────────────────────────────────────────────────

func TestMockAdapterEventsAreEmitted(t *testing.T) {
	mk := agentmock.NewCodex()
	mk.Queue(agentmock.Response{
		Events: []agent.Event{
			agentmock.CollaborationMCPEvent(1, "read_messages"),
			agentmock.CollaborationMCPEvent(2, "send_message"),
			agentmock.CollaborationMCPEvent(3, "submit_review"),
		},
		Result: agent.TurnResult{NativeSessionID: "sess-ev", FinalText: "done"},
	})
	var got []agent.Event
	_, err := mk.Run(context.Background(), baseSpec(agent.Codex), func(e agent.Event) { got = append(got, e) })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("events: want 3, got %d", len(got))
	}
}

func TestMockAdapterFailedMCPEventsAreRouted(t *testing.T) {
	mk := agentmock.NewClaude()
	mk.Queue(agentmock.Response{
		Events: []agent.Event{
			agentmock.CollaborationMCPFailedEvent(1, "send_message"),
		},
		Result: agent.TurnResult{
			NativeSessionID: "sess-fail",
			ToolFailures:    1,
			NativeError:     agent.ErrCollaborationUnavailable,
		},
	})
	var got []agent.Event
	result, err := mk.Run(context.Background(), baseSpec(agent.Claude), func(e agent.Event) { got = append(got, e) })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("events: want 1, got %d", len(got))
	}
	if result.ToolFailures != 1 {
		t.Fatalf("ToolFailures: want 1, got %d", result.ToolFailures)
	}
}

// ─── Reset ───────────────────────────────────────────────────────────────────

func TestMockAdapterReset(t *testing.T) {
	mk := agentmock.NewClaude()
	mk.QueueError(errors.New("boom"))
	mk.Reset()
	// After Reset, queue is gone → default fallback
	result, err := mk.Run(context.Background(), baseSpec(agent.Claude), nil)
	if err != nil {
		t.Fatalf("after Reset, default turn must succeed: %v", err)
	}
	if result.NativeSessionID == "" {
		t.Fatal("after Reset, default turn must produce a session id")
	}
	if mk.Calls() != 1 {
		t.Fatalf("Calls after Reset: want 1, got %d", mk.Calls())
	}
}

// ─── Concurrent safety ───────────────────────────────────────────────────────

func TestMockAdapterConcurrentRunsAreSafe(t *testing.T) {
	mk := agentmock.NewCodex()
	const goroutines = 20
	mk.QueueSuccess(goroutines, "sess-concurrent", "ok")
	errs := make(chan error, goroutines)
	for range goroutines {
		go func() {
			_, err := mk.Run(context.Background(), baseSpec(agent.Codex), nil)
			errs <- err
		}()
	}
	for range goroutines {
		if err := <-errs; err != nil {
			t.Errorf("concurrent run error: %v", err)
		}
	}
	if mk.Calls() != goroutines {
		t.Fatalf("Calls: want %d, got %d", goroutines, mk.Calls())
	}
}

// ─── Smoke: Claude stream events via Observer ─────────────────────────────────

func TestClaudeMockObserverRoundTrip(t *testing.T) {
	mk := agentmock.NewClaude()
	mk.Queue(agentmock.Response{
		Events: []agent.Event{
			agentmock.CollaborationMCPEvent(1, "get_objective"),
			agentmock.CollaborationMCPEvent(2, "submit_review"),
		},
		Result: agent.TurnResult{
			NativeSessionID: "claude-obs-sess",
			FinalText:       "LGTM",
		},
	})
	obs := agent.NewObserver(agent.Claude)
	var observations []agent.Observation
	_, err := mk.Run(context.Background(), baseSpec(agent.Claude), func(e agent.Event) {
		observations = append(observations, obs.Observe(e)...)
	})
	if err != nil {
		t.Fatal(err)
	}
	// CollaborationMCPEvents use item.completed with mcp_tool_call → ObservedCollaboration
	for _, o := range observations {
		if o.Kind != agent.ObservedCollaboration {
			t.Fatalf("expected ObservedCollaboration, got %v", o.Kind)
		}
	}
}

// ─── Smoke: Codex stream events via Observer ──────────────────────────────────

func TestCodexMockObserverRoundTrip(t *testing.T) {
	mk := agentmock.NewCodex()
	mk.Queue(agentmock.Response{
		Events: []agent.Event{
			agentmock.CollaborationMCPEvent(1, "read_messages"),
			agentmock.CollaborationMCPEvent(2, "get_objective"),
			agentmock.CollaborationMCPFailedEvent(3, "send_message"),
		},
		Result: agent.TurnResult{
			NativeSessionID: "codex-obs-sess",
			FinalText:       "objective read",
			ToolFailures:    1,
		},
	})
	obs := agent.NewObserver(agent.Codex)
	var observations []agent.Observation
	_, err := mk.Run(context.Background(), baseSpec(agent.Codex), func(e agent.Event) {
		observations = append(observations, obs.Observe(e)...)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(observations) != 3 {
		t.Fatalf("want 3 observations, got %d: %+v", len(observations), observations)
	}
	if observations[2].Kind != agent.ObservedCollaboration || !observations[2].Failed {
		t.Fatalf("3rd observation should be failed collaboration: %+v", observations[2])
	}
}

// ─── Smoke: sequential sessions (new → resume) ───────────────────────────────

func TestMockAdapterNewSessionThenResume(t *testing.T) {
	for _, mk := range []*agentmock.Adapter{agentmock.NewClaude(), agentmock.NewCodex()} {
		t.Run(string(mk.Kind()), func(t *testing.T) {
			const sessID = "00000000-0000-4000-8000-00000000cafe"

			// Turn 1: new session
			mk.Queue(agentmock.Response{
				Result: agent.TurnResult{NativeSessionID: sessID, FinalText: "started"},
			})
			spec1 := baseSpec(mk.Kind())
			spec1.NewSessionID = sessID
			spec1.Instructions = "You are a developer."
			r1, err := mk.Run(context.Background(), spec1, nil)
			if err != nil || r1.NativeSessionID != sessID {
				t.Fatalf("new session: err=%v session=%q", err, r1.NativeSessionID)
			}
			got1 := mk.LastSpec()
			if got1.NewSessionID != sessID {
				t.Fatalf("spec.NewSessionID not propagated: %q", got1.NewSessionID)
			}

			// Turn 2: resume
			mk.Queue(agentmock.Response{
				Result: agent.TurnResult{NativeSessionID: sessID, FinalText: "continued"},
			})
			spec2 := baseSpec(mk.Kind())
			spec2.NativeSessionID = sessID
			r2, err := mk.Run(context.Background(), spec2, nil)
			if err != nil || r2.NativeSessionID != sessID {
				t.Fatalf("resume: err=%v session=%q", err, r2.NativeSessionID)
			}
			got2 := mk.LastSpec()
			if got2.NativeSessionID != sessID {
				t.Fatalf("spec.NativeSessionID not propagated on resume: %q", got2.NativeSessionID)
			}
			if got2.Instructions != "" {
				t.Fatalf("Instructions must not be set on resume, got %q", got2.Instructions)
			}
		})
	}
}

// ─── Smoke: timeout-aware context ────────────────────────────────────────────

func TestMockAdapterRespectsContextDeadline(t *testing.T) {
	mk := agentmock.NewCodex()
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Millisecond)
	defer cancel()
	time.Sleep(5 * time.Millisecond) // ensure deadline has passed
	result, err := mk.Run(ctx, baseSpec(agent.Codex), nil)
	if err != nil {
		t.Fatalf("deadline must not return error: %v", err)
	}
	if !result.Interrupted {
		t.Fatal("deadline context must set Interrupted=true")
	}
}

// ─── Helpers ─────────────────────────────────────────────────────────────────

func baseSpec(kind agent.Kind) agent.TurnSpec {
	return agent.TurnSpec{
		Binary:  agent.Binary{Kind: kind, Path: fmt.Sprintf("/mock/%s", kind)},
		Workdir: "/mock/workdir",
		Prompt:  "do some work",
		Token:   "aet-mock-token",
		MCPURL:  "http://127.0.0.1:41001/mcp",
	}
}
