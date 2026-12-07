package uimock

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
)

// Chat stands in for the ACP adapters behind direct Chat. It streams a scripted
// reply, honours cancellation and keeps one session ID per conversation.
type Chat struct {
	// Steps progress chunks are emitted, Pace apart, before the reply.
	Steps int
	Pace  time.Duration

	mu       sync.Mutex
	sessions map[string]string
}

// Run answers one prompt.
func (c *Chat) Run(ctx context.Context, req acpclient.Prompt, emit func(acpclient.Update), onStart func(acpclient.Start)) (acpclient.Result, error) {
	key := req.Harness + "\x00" + req.Conversation
	c.mu.Lock()
	if c.sessions == nil {
		c.sessions = map[string]string{}
	}
	session, reused := c.sessions[key]
	if !reused {
		session = req.ResumeSessionID
		if session == "" {
			session = fmt.Sprintf("mock-chat-%d", len(c.sessions)+1)
		}
		c.sessions[key] = session
	}
	c.mu.Unlock()
	result := acpclient.Result{
		SessionID:      session,
		SessionReused:  reused,
		SessionResumed: !reused && req.ResumeSessionID != "",
		StopReason:     "end_turn",
	}
	if onStart != nil {
		onStart(acpclient.Start{Reused: result.SessionReused, Resumed: result.SessionResumed})
	}
	for i := 1; i <= c.Steps; i++ {
		select {
		case <-ctx.Done():
			result.StopReason = "cancelled"
			return result, ctx.Err()
		case <-time.After(c.Pace):
		}
		emit(acpclient.Update{Text: fmt.Sprintf("AgentMock chunk %d of %d. ", i, c.Steps)})
	}
	emit(acpclient.Update{Text: "AgentMock reply from " + req.Harness + "; no provider was called."})
	return result, nil
}

// Close implements the chat transport.
func (*Chat) Close() error { return nil }
