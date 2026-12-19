package acpclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	acp "github.com/coder/acp-go-sdk"
	"github.com/go-logr/logr"
)

func TestACPPoolKeyIsolation(t *testing.T) {
	a := acpPoolKey("CLAUDE", "/usr/local/bin/claude", "/repo", "project-a/agent-a", "")
	b := acpPoolKey("CLAUDE", "/usr/local/bin/claude", "/repo", "project-b/agent-a", "")
	c := acpPoolKey("CODEX", "/usr/local/bin/codex", "/repo", "project-a/agent-a", "")
	if a == b || a == c || strings.Contains(a, "/repo-other") {
		t.Fatalf("ACP conversation key not scoped correctly")
	}
	if acpPoolKey("CLAUDE", "/bin/claude", "/repo", "", "") != "" {
		t.Fatal("one-shot execution must not be pooled")
	}
	modelA := acpPoolKey("CLAUDE", "/usr/local/bin/claude", "/repo", "project-a/agent-a", "sonnet")
	modelB := acpPoolKey("CLAUDE", "/usr/local/bin/claude", "/repo", "project-a/agent-a", "opus")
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
	resumeSupport  = "AE_TEST_ACP_RESUME"
)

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
	acp.Agent
	conn  *acp.AgentSideConnection
	mode  string
	model string
	meta  string
}

func (a *fakeAdapter) Initialize(context.Context, acp.InitializeRequest) (acp.InitializeResponse, error) {
	response := acp.InitializeResponse{ProtocolVersion: acp.ProtocolVersionNumber}
	if a.mode != "absent" {
		response.AgentCapabilities.SessionCapabilities.Resume = &acp.SessionResumeCapabilities{}
	}
	return response, nil
}

func (a *fakeAdapter) Prompt(ctx context.Context, request acp.PromptRequest) (acp.PromptResponse, error) {
	if request.Prompt[0].Text.Text == "ask for permission" {
		permission := acp.RequestPermissionRequest{
			SessionId: request.SessionId,
			ToolCall:  acp.ToolCallUpdate{ToolCallId: "write"},
			Options: []acp.PermissionOption{{
				OptionId: "allow",
				Name:     "Allow once",
				Kind:     acp.PermissionOptionKindAllowOnce,
			}},
		}
		if response, err := a.conn.RequestPermission(ctx, permission); err == nil && response.Outcome.Cancelled == nil {
			return acp.PromptResponse{}, errors.New("permission must not be granted")
		}
		return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
	}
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
	needsProcessTable(t)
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
		{
			name:    "continues the stored session",
			support: "supported",
			resume:  "old",
			want:    "old|follow up",
			resumed: true,
		},
		{name: "starts fresh without a stored session", support: "supported", want: "fresh|full context"},
		{
			name:    "starts fresh when the adapter cannot resume",
			support: "absent",
			resume:  "old",
			want:    "fresh|full context",
		},
		{
			name:    "starts fresh when the session is gone",
			support: "failing",
			resume:  "old",
			want:    "fresh|full context",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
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
				Harness:         "CLAUDE",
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
			if text != tc.want || result.SessionResumed != tc.resumed || started.Resumed != tc.resumed || started.Reused || started.SessionID == "" || started.SessionID != result.SessionID {
				t.Fatalf("sent %q, resumed=%t, start=%+v", text, result.SessionResumed, started)
			}
			text = ""
			again, err := pool.Run(ctx, prompt, func(update Update) { text += update.Text }, nil)
			if err != nil || !again.SessionReused || again.SessionResumed || !strings.HasSuffix(text, "|follow up") {
				t.Fatalf("reuse: %q %+v %v", text, again, err)
			}
		})
	}
}

func TestCancelledPromptReturnsWhenTheAdapterIgnoresItsInput(t *testing.T) {
	unread, stdin := io.Pipe()
	stdout, adapter := io.Pipe()
	defer adapter.Close()
	session := &acpChatSession{id: "session", client: &desktopACPClient{}}
	session.conn = acp.NewClientSideConnection(session.client, stdin, stdout)
	closed := make(chan struct{})
	session.shutdown = func() error {
		close(closed)
		return unread.Close()
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := session.prompt(ctx, strings.Repeat("x", 1<<10))
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("the prompt returned before it was cancelled: %v", err)
	default:
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a prompt that was never read succeeded")
		}
	case <-time.After(cancelGrace + 5*time.Second):
		t.Fatal("the cancelled prompt did not return")
	}
	select {
	case <-closed:
	default:
		t.Fatal("the session was not closed")
	}
}

const (
	strictOptions = `"disallowedTools":["Agent","ListAgents","ReportFindings","ScheduleWakeup"],` +
		`"settings":{"autoMemoryEnabled":false,"disableClaudeAiConnectors":true,"skillListingBudgetFraction":0.0001,"skillListingMaxDescChars":120`
	strictMeta   = `|meta={"claudeCode":{"options":{` + strictOptions + `}}}}`
	excludedMeta = `|meta={"claudeCode":{"options":{` + strictOptions + `,"skillOverrides":{"comfy":"off"}}}}}`
)

func runLaunch(t *testing.T, pool *Pool, dir, harness, resume string, launch agent.LaunchConfig) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var text string
	turnPrompt := Prompt{
		Harness:         harness,
		NativePath:      filepath.Join(dir, strings.ToLower(harness)),
		Directory:       dir,
		Text:            "go",
		FollowUp:        "again",
		Conversation:    "chat",
		ResumeSessionID: resume,
		Launch:          launch,
	}
	_, err := pool.Run(ctx, turnPrompt, func(update Update) { text += update.Text }, nil)
	return text, err
}

func excluding(t *testing.T, skills ...string) agent.LaunchConfig {
	t.Helper()
	launch, err := agent.ResolveLaunch(agent.Claude, false, agent.LaunchPreferences{ExcludedSkills: skills})
	if err != nil {
		t.Fatal(err)
	}
	return launch
}

func TestACPLaunchCarriesSkillOverrides(t *testing.T) {
	needsProcessTable(t)
	dir := fakeAdapterDir(t, "CLAUDE", "")
	text, err := runLaunch(t, newTestPool(t), dir, "CLAUDE", "", excluding(t, "comfy"))
	if err != nil || text != "fresh|go"+excludedMeta {
		t.Fatalf("new session: %q, %v", text, err)
	}
	text, err = runLaunch(t, newTestPool(t), dir, "CLAUDE", "old", excluding(t, "comfy"))
	if err != nil || text != "old|again"+excludedMeta {
		t.Fatalf("resumed session: %q, %v", text, err)
	}
	text, err = runLaunch(t, newTestPool(t), dir, "CLAUDE", "", excluding(t))
	if err != nil || text != "fresh|go"+strictMeta {
		t.Fatalf("a role without exclusions still gets the strict isolation: %q, %v", text, err)
	}
	text, err = runLaunch(t, newTestPool(t), dir, "CLAUDE", "", agent.LaunchConfig{})
	if err != nil || text != "fresh|go" {
		t.Fatalf("an unresolved launch must send no overrides: %q, %v", text, err)
	}
}

func TestACPLaunchChangeStartsANewSession(t *testing.T) {
	needsProcessTable(t)
	dir := fakeAdapterDir(t, "CLAUDE", "")
	pool := newTestPool(t)
	if text, err := runLaunch(t, pool, dir, "CLAUDE", "", agent.LaunchConfig{}); err != nil || text != "fresh|go" {
		t.Fatalf("first: %q, %v", text, err)
	}
	if text, err := runLaunch(t, pool, dir, "CLAUDE", "", agent.LaunchConfig{}); err != nil || text != "fresh|again" {
		t.Fatalf("an unchanged launch must reuse the live session: %q, %v", text, err)
	}
	if text, err := runLaunch(t, pool, dir, "CLAUDE", "", excluding(t, "comfy")); err != nil || text != "fresh|go"+excludedMeta {
		t.Fatalf("a changed launch reused a live session: %q, %v", text, err)
	}
}

func TestACPLaunchRefusesUnenforceableOverrides(t *testing.T) {
	dir := fakeAdapterDir(t, "CODEX", "codex")
	pool := newTestPool(t)
	launch := agent.LaunchConfig{
		Kind:           agent.Codex,
		Profile:        agent.LaunchNative,
		ExcludedSkills: []string{"comfy"},
	}
	if _, err := runLaunch(t, pool, dir, "CODEX", "", launch); !errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		t.Fatalf("a Codex exclusion must be refused: %v", err)
	}
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if len(pool.owned) != 0 {
		t.Fatal("an adapter started for a refused launch")
	}
}

func TestACPPermissionDenialIsScopedToThePrompt(t *testing.T) {
	toAdapter, clientOutput := io.Pipe()
	toClient, adapterOutput := io.Pipe()
	adapter := &fakeAdapter{}
	adapter.conn = acp.NewAgentSideConnection(adapter, adapterOutput, toAdapter)
	client := &desktopACPClient{}
	session := &acpChatSession{
		id:       "session",
		client:   client,
		conn:     acp.NewClientSideConnection(client, clientOutput, toClient),
		shutdown: func() error { return errors.Join(clientOutput.Close(), adapterOutput.Close()) },
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	pool := New(time.Minute, logr.Discard())
	prompt := Prompt{
		Harness:      "CODEX",
		NativePath:   "/mock/codex",
		Directory:    t.TempDir(),
		Conversation: "chat",
		Text:         "ask for permission",
	}
	key := acpPoolKey(prompt.Harness, prompt.NativePath, prompt.Directory, prompt.Conversation, prompt.Model)
	key += "\x00launch:" + prompt.Launch.Fingerprint()
	pool.sessions = map[string]*acpChatSession{key: session}
	t.Cleanup(func() {
		if err := pool.Close(); err != nil {
			t.Error(err)
		}
	})
	blocked, err := pool.Run(ctx, prompt, nil, nil)
	if err != nil || blocked.Approval.Requested != 1 || blocked.Approval.Last == nil || blocked.Approval.Last.Outcome != ApprovalUnattended || blocked.StopReason != "cancelled" {
		t.Fatalf("expected a blocked permission, got %+v, %v", blocked, err)
	}
	prompt.FollowUp = "read only"
	next, err := pool.Run(ctx, prompt, nil, nil)
	if err != nil || !next.SessionReused || next.Approval.Requested != 0 || next.StopReason != "end_turn" {
		t.Fatalf("blocked permission carried over to the next turn: %+v, %v", next, err)
	}
}

// needsProcessTable skips a test that tracks native process trees. Antra reads
// the process table only on macOS, its one supported platform; elsewhere the
// table is unavailable and these tests cannot run.
func needsProcessTable(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("needs the macOS process table")
	}
}

// What reaches claude-agent-acp is what the Owner's choice resolves to: the
// last hop between the Settings page and a native Claude session.
func TestSessionMetaCarriesTheOwnersIsolationToTheAdapter(t *testing.T) {
	resolve := func(choice agent.IsolationChoice) agent.LaunchConfig {
		t.Helper()
		launch, err := agent.ResolveLaunch(agent.Claude, false, agent.LaunchPreferences{Isolation: choice})
		if err != nil {
			t.Fatal(err)
		}
		return launch
	}
	options := func(meta map[string]any) map[string]any {
		t.Helper()
		code, _ := meta["claudeCode"].(map[string]any)
		out, _ := code["options"].(map[string]any)
		return out
	}

	meta, err := sessionMeta("CLAUDE", resolve(agent.IsolationChoice{}))
	if err != nil {
		t.Fatal(err)
	}
	optimized := options(meta)
	if _, ok := optimized["settings"]; !ok || len(optimized["disallowedTools"].([]string)) != 4 {
		t.Fatalf("Optimized must send the strict settings and denied tools: %+v", optimized)
	}

	meta, err = sessionMeta("CLAUDE", resolve(agent.IsolationChoice{Mode: agent.IsolationNativeDefaults}))
	if err != nil || meta != nil {
		t.Fatalf("Native defaults must send the adapter nothing: %+v %v", meta, err)
	}

	meta, err = sessionMeta("CLAUDE", resolve(agent.IsolationChoice{Mode: agent.IsolationCustom, Levers: []agent.Lever{agent.LeverSubagents}}))
	if err != nil {
		t.Fatal(err)
	}
	custom := options(meta)
	if _, ok := custom["settings"]; ok || len(custom["disallowedTools"].([]string)) != 1 {
		t.Fatalf("Custom with one lever must send that lever only: %+v", custom)
	}

	codex, err := agent.ResolveLaunch(agent.Codex, false, agent.LaunchPreferences{Isolation: agent.IsolationChoice{Mode: agent.IsolationOptimized}})
	if err != nil {
		t.Fatal(err)
	}
	if meta, err := sessionMeta("CODEX", codex); err != nil || meta != nil {
		t.Fatalf("Codex has no isolation levers: %+v %v", meta, err)
	}
}
