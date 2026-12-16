package acpclient

import (
	"context"
	"fmt"
	"sync"

	"github.com/coder/acp-go-sdk"
)

type (
	Command      = acp.AvailableCommand
	Usage        = acp.Usage
	ContextUsage = acp.SessionUsageUpdate
)

type desktopACPClient struct {
	mu                sync.Mutex
	updates           func(Update)
	approve           Approver
	promptSession     acp.SessionId
	permissionBlocked bool
	commands          []acp.AvailableCommand
	usage             *acp.SessionUsageUpdate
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
		})
	case u.ToolCallUpdate != nil:
		status := ""
		if u.ToolCallUpdate.Status != nil {
			status = fmt.Sprint(*u.ToolCallUpdate.Status)
		}
		c.updates(Update{ToolID: string(u.ToolCallUpdate.ToolCallId), Status: status})
	}
	return nil
}

type Update struct {
	Text   string
	ToolID string
	Label  string
	Status string
	Usage  *acp.SessionUsageUpdate
}

func (c *desktopACPClient) emitUsage() {
	if c.updates != nil && c.usage != nil {
		c.updates(Update{Usage: c.usage})
	}
}

// beginPrompt scopes updates, the Approver and the permission record to one
// prompt of one session.
func (c *desktopACPClient) beginPrompt(session acp.SessionId, emit func(Update), approve Approver) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.updates = emit
	c.approve = approve
	c.promptSession = session
	c.permissionBlocked = false
	c.emitUsage()
}

// endPrompt detaches the prompt and reports whether any permission request of
// that prompt was not granted.
func (c *desktopACPClient) endPrompt() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	blocked := c.permissionBlocked
	c.updates = nil
	c.approve = nil
	c.promptSession = ""
	c.permissionBlocked = false
	return blocked
}

// permissionTarget returns the prompt's Approver for a request of its session.
func (c *desktopACPClient) permissionTarget(session acp.SessionId) (Approver, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	current := c.promptSession != "" && c.promptSession == session
	if !current {
		return nil, false
	}
	return c.approve, true
}

func (c *desktopACPClient) recordBlocked(session acp.SessionId) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.promptSession != "" && c.promptSession == session {
		c.permissionBlocked = true
	}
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
