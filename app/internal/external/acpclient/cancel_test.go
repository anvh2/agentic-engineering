package acpclient

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// Stopping a chat ends its prompt even when the adapter does not read it.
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
