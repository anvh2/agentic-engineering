package acpclient

import (
	"strings"
	"testing"
	"time"
)

func TestACPPoolKeyIsolation(t *testing.T) {
	a := acpPoolKey("Claude", "/usr/local/bin/claude", "/repo", "project-a/agent-a")
	b := acpPoolKey("Claude", "/usr/local/bin/claude", "/repo", "project-b/agent-a")
	c := acpPoolKey("Codex", "/usr/local/bin/codex", "/repo", "project-a/agent-a")
	if a == b || a == c || strings.Contains(a, "/repo-other") {
		t.Fatalf("ACP conversation key not scoped correctly")
	}
	if acpPoolKey("Claude", "/bin/claude", "/repo", "") != "" {
		t.Fatal("one-shot execution must not be pooled")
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
