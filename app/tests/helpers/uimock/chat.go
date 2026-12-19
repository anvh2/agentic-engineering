package uimock

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
)

type Chat struct {
	Steps int
	Pace  time.Duration

	mu       sync.Mutex
	sessions map[string]string
}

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
		onStart(acpclient.Start{Reused: result.SessionReused, Resumed: result.SessionResumed, SessionID: result.SessionID})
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

// RespondPermission refuses every decision: the UI mock never raises approval
// requests.
func (*Chat) RespondPermission(string, string, string) error {
	return acpclient.ErrApprovalNotPending
}

// RespondDecision refuses every answer: the UI mock never raises decisions.
func (*Chat) RespondDecision(string, string, acpclient.DecisionAnswer) error {
	return acpclient.ErrApprovalNotPending
}

func (*Chat) Close() error { return nil }
