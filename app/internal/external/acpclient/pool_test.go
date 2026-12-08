package acpclient

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/go-logr/logr"
)

func TestACPPoolKeyIsolation(t *testing.T) {
	a := acpPoolKey("Claude", "/usr/local/bin/claude", "/repo", "project-a/agent-a", "")
	b := acpPoolKey("Claude", "/usr/local/bin/claude", "/repo", "project-b/agent-a", "")
	c := acpPoolKey("Codex", "/usr/local/bin/codex", "/repo", "project-a/agent-a", "")
	if a == b || a == c || strings.Contains(a, "/repo-other") {
		t.Fatalf("ACP conversation key not scoped correctly")
	}
	if acpPoolKey("Claude", "/bin/claude", "/repo", "", "") != "" {
		t.Fatal("one-shot execution must not be pooled")
	}
	// Verify that different models produce different keys
	modelA := acpPoolKey("Claude", "/usr/local/bin/claude", "/repo", "project-a/agent-a", "sonnet")
	modelB := acpPoolKey("Claude", "/usr/local/bin/claude", "/repo", "project-a/agent-a", "opus")
	if modelA == modelB || modelA == a {
		t.Fatal("ACP conversation key must be scoped by model")
	}
}

func TestACPPoolKeepsThenExpiresIdleSession(t *testing.T) {
	closed := make(chan struct{})
	session := &acpChatSession{busy: true, shutdown: func() error { close(closed); return nil }}
	p := &Pool{
		sessions:    map[string]*acpChatSession{"chat": session},
		idleTimeout: 30 * time.Millisecond,
	}
	p.runs.Add(1)
	p.release("chat", session, true)
	p.mu.Lock()
	kept := p.sessions["chat"] == session && !session.busy
	p.mu.Unlock()
	if !kept {
		t.Fatal("session should remain available after a successful turn")
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("idle ACP adapter was not closed")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sessions["chat"] != nil {
		t.Fatal("expired ACP conversation remains pooled")
	}
}

func TestACPPoolFailureClosesSession(t *testing.T) {
	closed := make(chan struct{})
	session := &acpChatSession{busy: true, shutdown: func() error { close(closed); return nil }}
	p := &Pool{sessions: map[string]*acpChatSession{"chat": session}}
	p.runs.Add(1)
	p.release("chat", session, false)
	select {
	case <-closed:
	default:
		t.Fatal("failed or cancelled prompt must evict adapter")
	}
}

func TestACPPoolShutdownClosesBusySessions(t *testing.T) {
	closed := make(chan struct{})
	session := &acpChatSession{busy: true, shutdown: func() error { close(closed); return nil }}
	p := &Pool{sessions: map[string]*acpChatSession{"chat": session}}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	default:
		t.Fatal("shutdown must stop active adapter")
	}
}

func TestACPPoolShutdownCancelsIdleTimer(t *testing.T) {
	closed := make(chan struct{})
	session := &acpChatSession{busy: true, shutdown: func() error { close(closed); return nil }}
	p := &Pool{
		sessions:    map[string]*acpChatSession{"chat": session},
		owned:       map[*acpChatSession]struct{}{session: {}},
		idleTimeout: time.Hour,
	}
	p.runs.Add(1)
	p.release("chat", session, true)
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	default:
		t.Fatal("shutdown must stop sessions with a pending idle timer")
	}
}

func TestACPPoolShutdownClosesOneShotSession(t *testing.T) {
	closed := make(chan struct{})
	session := &acpChatSession{shutdown: func() error { close(closed); return nil }}
	p := &Pool{owned: map[*acpChatSession]struct{}{session: {}}}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	default:
		t.Fatal("shutdown must close a one-shot session outside the conversation map")
	}
}

const (
	fakeAdapterEnv = "AE_TEST_ACP_ADAPTER"
	// resumeSupport selects the fake adapter's behaviour: supported, absent or
	// failing.
	resumeSupport = "AE_TEST_ACP_RESUME"
)

// TestFakeACPAdapter is not a test. It is the ACP adapter the resume test
// launches in place of claude-agent-acp.
func TestFakeACPAdapter(t *testing.T) {
	if os.Getenv(fakeAdapterEnv) != "1" {
		return
	}
	adapter := &fakeAdapter{mode: os.Getenv(resumeSupport)}
	adapter.conn = acp.NewAgentSideConnection(adapter, os.Stdout, os.Stdin)
	<-adapter.conn.Done()
	os.Exit(0)
}

type fakeAdapter struct {
	acp.Agent // unused operations
	conn      *acp.AgentSideConnection
	mode      string
	model     string // the model selected on the session, empty when untouched
	meta      string // the _meta the session was created or resumed with
}

func (a *fakeAdapter) Initialize(context.Context, acp.InitializeRequest) (acp.InitializeResponse, error) {
	response := acp.InitializeResponse{ProtocolVersion: acp.ProtocolVersionNumber}
	if a.mode != "absent" {
		response.AgentCapabilities.SessionCapabilities.Resume = &acp.SessionResumeCapabilities{}
	}
	return response, nil
}

// Prompt echoes which session received which text.
func (a *fakeAdapter) Prompt(ctx context.Context, request acp.PromptRequest) (acp.PromptResponse, error) {
	echo := string(request.SessionId) + "|" + request.Prompt[0].Text.Text
	if a.model != "" {
		echo += "|model=" + a.model
	}
	if a.meta != "" {
		echo += "|meta=" + a.meta
	}
	notification := acp.SessionNotification{
		SessionId: request.SessionId,
		Update:    acp.UpdateAgentMessageText(echo),
	}
	if err := a.conn.SessionUpdate(ctx, notification); err != nil {
		return acp.PromptResponse{}, err
	}
	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
}

func TestACPSessionResume(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		support string
		resume  string
		want    string
		resumed bool
	}{
		{name: "continues the stored session", support: "supported", resume: "old", want: "old|follow up", resumed: true},
		{name: "starts fresh without a stored session", support: "supported", want: "fresh|full context"},
		{name: "starts fresh when the adapter cannot resume", support: "absent", resume: "old", want: "fresh|full context"},
		{name: "starts fresh when the session is gone", support: "failing", resume: "old", want: "fresh|full context"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			// The adapter is looked up beside the native executable, and runs
			// with a clean environment, so the script sets what it needs.
			script := fmt.Sprintf("#!/bin/sh\n%s=1 %s=%s exec %q -test.run='^TestFakeACPAdapter$'\n",
				fakeAdapterEnv, resumeSupport, tc.support, binary)
			if err := os.WriteFile(filepath.Join(dir, "claude-agent-acp"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			pool := New(time.Minute, logr.Discard())
			defer func() {
				if err := pool.Close(); err != nil {
					t.Error(err)
				}
			}()
			var text string
			var started Start
			prompt := Prompt{
				Harness:         "Claude",
				NativePath:      filepath.Join(dir, "claude"),
				Directory:       dir,
				Text:            "full context",
				FollowUp:        "follow up",
				Conversation:    "chat",
				ResumeSessionID: tc.resume,
			}
			result, err := pool.Run(ctx, prompt, func(update Update) { text += update.Text }, func(state Start) { started = state })
			if err != nil {
				t.Fatal(err)
			}
			if text != tc.want || result.SessionResumed != tc.resumed || started.Resumed != tc.resumed || started.Reused {
				t.Fatalf("sent %q, resumed=%t, start=%+v", text, result.SessionResumed, started)
			}
			// A live pooled session needs no resume and receives the follow-up.
			text = ""
			again, err := pool.Run(ctx, prompt, func(update Update) { text += update.Text }, nil)
			if err != nil || !again.SessionReused || again.SessionResumed || !strings.HasSuffix(text, "|follow up") {
				t.Fatalf("reuse: %q %+v %v", text, again, err)
			}
		})
	}
}
