package acpclient

import (
	"context"
	"fmt"
	"sync"

	"github.com/coder/acp-go-sdk"
)

// ACP public metadata retains the protocol's existing JSON contract.
type (
	Command      = acp.AvailableCommand
	Usage        = acp.Usage
	ContextUsage = acp.SessionUsageUpdate
)

// ACP callbacks are deliberately restricted until scoped filesystem and
// interactive permission support are implemented.
type desktopACPClient struct {
	mu       sync.Mutex
	updates  func(Update)
	commands []acp.AvailableCommand
	usage    *acp.SessionUsageUpdate
}

func (c *desktopACPClient) RequestPermission(_ context.Context, _ acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	return acp.RequestPermissionResponse{}, fmt.Errorf("permission requires explicit approval; unavailable in ACP preview")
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

// Update is a user-visible ACP notification. Private reasoning is omitted.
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

func (c *desktopACPClient) setUpdates(emit func(Update)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.updates = emit
	c.emitUsage()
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
