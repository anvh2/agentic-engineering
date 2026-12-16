package acpclient

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/acp-go-sdk"
)

type (
	Command      = acp.AvailableCommand
	Usage        = acp.Usage
	ContextUsage = acp.SessionUsageUpdate
)

type desktopACPClient struct {
	mu            sync.Mutex
	updates       func(Update)
	promptSession acp.SessionId
	commands      []acp.AvailableCommand
	usage         *acp.SessionUsageUpdate

	// Interactive approval: approvals routes Owner decisions, scope names the
	// conversation allowed to answer, and turn closes when the prompt ends or
	// is stopped so every pending request is answered as cancelled.
	approvals       *approvals
	approvalTimeout time.Duration
	scope           string
	turn            chan struct{}
	turnOnce        *sync.Once
	approval        ApprovalSummary
	// waiting counts requests still recording their outcome; endPrompt waits
	// for them so the turn's summary always includes how each one ended.
	waiting int
	settled *sync.Cond
}

// RequestPermission forwards the adapter's request to the Owner and waits for
// a decision without holding the client lock. It never approves on its own:
// with no live turn or no way to ask, the request is answered as cancelled,
// which ACP defines as "the user did not respond".
func (c *desktopACPClient) RequestPermission(ctx context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	cancelled := acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}
	c.mu.Lock()
	if c.promptSession == "" || c.promptSession != req.SessionId || c.updates == nil || c.approvals == nil || c.scope == "" {
		if c.promptSession != "" && c.promptSession == req.SessionId {
			c.approval.Requested++
			c.approval.Last = &PermissionResolution{Outcome: ApprovalUnattended}
		}
		c.mu.Unlock()
		return cancelled, nil
	}
	id, err := newApprovalID()
	if err != nil {
		c.mu.Unlock()
		return cancelled, nil
	}
	timeout := c.approvalTimeout
	if timeout <= 0 {
		timeout = DefaultApprovalTimeout
	}
	pending := c.approvals.register(id, c.scope, req.Options)
	defer c.approvals.drop(id)
	turn := c.turn
	title, kind := permissionTitle(req.ToolCall)
	c.approval.Requested++
	c.waiting++
	c.updates(Update{Permission: &PermissionRequest{
		ID:         id,
		SessionID:  string(req.SessionId),
		ToolCallID: string(req.ToolCall.ToolCallId),
		Title:      title,
		ToolKind:   kind,
		Input:      clip(toolOutput(nil, req.ToolCall.RawInput), toolInputLimit),
		Options:    permissionOptions(req.Options),
		ExpiresAt:  time.Now().Add(timeout).UTC(),
	}})
	c.mu.Unlock()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	resolution := PermissionResolution{ID: id}
	select {
	case option := <-pending.decided:
		resolution.Outcome, resolution.OptionID, resolution.OptionKind = ApprovalSelected, option, pending.options[option]
	case <-turn:
		resolution.Outcome = ApprovalStopped
	case <-ctx.Done():
		resolution.Outcome = ApprovalDisconnected
	case <-timer.C:
		resolution.Outcome = ApprovalTimedOut
	}
	c.mu.Lock()
	if c.turn == turn {
		c.approval.Last = &resolution
		if c.updates != nil {
			c.updates(Update{PermissionResolved: &resolution})
		}
	}
	c.waiting--
	if c.waiting == 0 && c.settled != nil {
		c.settled.Broadcast()
	}
	c.mu.Unlock()
	if resolution.Outcome != ApprovalSelected {
		return cancelled, nil
	}
	return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(acp.PermissionOptionId(resolution.OptionID))}, nil
}

const toolInputLimit = 2048

func clip(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut] + " …"
}

func (c *desktopACPClient) SessionUpdate(_ context.Context, n acp.SessionNotification) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n.Update.AvailableCommandsUpdate != nil {
		c.commands = n.Update.AvailableCommandsUpdate.AvailableCommands
	}
	if n.Update.UsageUpdate != nil {
		c.usage = n.Update.UsageUpdate
		c.emitUsage()
	}
	if c.updates == nil {
		return nil
	}
	u := n.Update
	switch {
	case u.AgentMessageChunk != nil:
		if t := u.AgentMessageChunk.Content.Text; t != nil {
			c.updates(Update{Text: t.Text})
		}
	case u.ToolCall != nil:
		c.updates(Update{
			ToolID: string(u.ToolCall.ToolCallId),
			Label:  u.ToolCall.Title,
			Status: string(u.ToolCall.Status),
			Output: toolOutput(u.ToolCall.Content, u.ToolCall.RawOutput),
		})
	case u.ToolCallUpdate != nil:
		status := ""
		if u.ToolCallUpdate.Status != nil {
			status = fmt.Sprint(*u.ToolCallUpdate.Status)
		}
		label := ""
		if u.ToolCallUpdate.Title != nil {
			label = *u.ToolCallUpdate.Title
		}
		c.updates(Update{ToolID: string(u.ToolCallUpdate.ToolCallId), Label: label, Status: status, Output: toolOutput(u.ToolCallUpdate.Content, u.ToolCallUpdate.RawOutput)})
	}
	return nil
}

// toolOutput prefers protocol display text and falls back to structured raw output.
func toolOutput(content []acp.ToolCallContent, raw any) string {
	var parts []string
	for _, block := range content {
		if block.Content != nil && block.Content.Content.Text != nil {
			parts = append(parts, block.Content.Content.Text.Text)
		}
	}
	if output := strings.Join(parts, "\n"); output != "" {
		return output
	}
	if raw == nil {
		return ""
	}
	if output, ok := raw.(string); ok {
		return output
	}
	if output, err := json.MarshalIndent(raw, "", "  "); err == nil {
		return string(output)
	}
	return ""
}

type Update struct {
	Text               string
	ToolID             string
	Label              string
	Status             string
	Output             string
	Usage              *acp.SessionUsageUpdate
	Permission         *PermissionRequest
	PermissionResolved *PermissionResolution
}

func (c *desktopACPClient) emitUsage() {
	if c.updates != nil && c.usage != nil {
		c.updates(Update{Usage: c.usage})
	}
}

func (c *desktopACPClient) beginPrompt(session acp.SessionId, emit func(Update), scope string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.updates = emit
	c.promptSession = session
	c.scope = scope
	c.turn = make(chan struct{})
	c.turnOnce = &sync.Once{}
	c.approval = ApprovalSummary{}
	c.emitUsage()
}

func (c *desktopACPClient) attachApprovals(a *approvals, timeout time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.approvals, c.approvalTimeout = a, timeout
}

// stopTurn answers every pending permission request of the current turn as
// cancelled. It is safe to call more than once and from any goroutine.
func (c *desktopACPClient) stopTurn() {
	c.mu.Lock()
	turn, once := c.turn, c.turnOnce
	c.mu.Unlock()
	if once != nil {
		once.Do(func() { close(turn) })
	}
}

func (c *desktopACPClient) endPrompt() ApprovalSummary {
	c.stopTurn()
	c.mu.Lock()
	defer c.mu.Unlock()
	// stopTurn released every waiting request; let each record its outcome.
	for c.waiting > 0 {
		if c.settled == nil {
			c.settled = sync.NewCond(&c.mu)
		}
		c.settled.Wait()
	}
	summary := c.approval
	c.updates = nil
	c.promptSession = ""
	c.scope = ""
	c.turn = nil
	c.turnOnce = nil
	c.approval = ApprovalSummary{}
	return summary
}

func (c *desktopACPClient) supports(name string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, command := range c.commands {
		if command.Name == name {
			return true
		}
	}
	return false
}

func (c *desktopACPClient) metadata() ([]acp.AvailableCommand, *acp.SessionUsageUpdate) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]acp.AvailableCommand{}, c.commands...), c.usage
}

func (c *desktopACPClient) WriteTextFile(_ context.Context, _ acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	return acp.WriteTextFileResponse{}, fmt.Errorf("ACP client capability not granted")
}

func (c *desktopACPClient) ReadTextFile(_ context.Context, _ acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	return acp.ReadTextFileResponse{}, fmt.Errorf("ACP client capability not granted")
}

func (c *desktopACPClient) CreateTerminal(_ context.Context, _ acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	return acp.CreateTerminalResponse{}, fmt.Errorf("ACP client capability not granted")
}

func (c *desktopACPClient) TerminalOutput(_ context.Context, _ acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, fmt.Errorf("ACP client capability not granted")
}

func (c *desktopACPClient) ReleaseTerminal(_ context.Context, _ acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, fmt.Errorf("ACP client capability not granted")
}

func (c *desktopACPClient) WaitForTerminalExit(_ context.Context, _ acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, fmt.Errorf("ACP client capability not granted")
}

func (c *desktopACPClient) KillTerminal(_ context.Context, _ acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, fmt.Errorf("ACP client capability not granted")
}
