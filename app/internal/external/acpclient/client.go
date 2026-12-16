package acpclient

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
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
	promptSession     acp.SessionId
	permissionBlocked bool
	commands          []acp.AvailableCommand
	usage             *acp.SessionUsageUpdate
}

func (c *desktopACPClient) RequestPermission(_ context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.promptSession != "" && c.promptSession == req.SessionId {
		c.permissionBlocked = true
	}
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
	Text   string
	ToolID string
	Label  string
	Status string
	Output string
	Usage  *acp.SessionUsageUpdate
}

func (c *desktopACPClient) emitUsage() {
	if c.updates != nil && c.usage != nil {
		c.updates(Update{Usage: c.usage})
	}
}

func (c *desktopACPClient) beginPrompt(session acp.SessionId, emit func(Update)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.updates = emit
	c.promptSession = session
	c.permissionBlocked = false
	c.emitUsage()
}

func (c *desktopACPClient) endPrompt() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	blocked := c.permissionBlocked
	c.updates = nil
	c.promptSession = ""
	c.permissionBlocked = false
	return blocked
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
