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
	// usage is the session's latest context report, merged across updates
	// (see mergeUsage). session is the adapter session this client serves,
	// known from its first prompt; costFresh tells whether the cost in usage
	// was reported during the current prompt.
	usage     *acp.SessionUsageUpdate
	session   acp.SessionId
	costFresh bool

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

// exchange is one adapter request waiting for the Owner. Permission requests
// and Decision forms share it, so scope, timeout, stop and disconnect rules
// are defined once.
type exchange struct {
	id      string
	pending *pendingApproval
	turn    chan struct{}
	timeout time.Duration
}

// open registers a request for the live turn and announces it to the Owner,
// without holding the client lock afterwards. session is the adapter session
// the request names, or empty when the protocol does not carry it, in which
// case the live prompt's session is meant. It reports false when the turn
// cannot ask the Owner (no live turn, no way to ask); a request of the live
// session is then counted as unattended. It never answers on the Owner's
// behalf.
func (c *desktopACPClient) open(session acp.SessionId, check func(any) error, announce func(id string, expires time.Time) Update) (*exchange, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	live := c.promptSession != "" && (session == "" || c.promptSession == session)
	if !live || c.updates == nil || c.approvals == nil || c.scope == "" {
		if live {
			c.approval.Requested++
			c.approval.Last = &PermissionResolution{Outcome: ApprovalUnattended}
		}
		return nil, false
	}
	id, err := newApprovalID()
	if err != nil {
		return nil, false
	}
	timeout := c.approvalTimeout
	if timeout <= 0 {
		timeout = DefaultApprovalTimeout
	}
	ex := &exchange{id: id, pending: c.approvals.register(id, c.scope, check), turn: c.turn, timeout: timeout}
	c.approval.Requested++
	c.waiting++
	c.updates(announce(id, time.Now().Add(timeout).UTC()))
	return ex, true
}

// await blocks until the Owner answers or the request ends another way, and
// always releases the registration.
func (c *desktopACPClient) await(ctx context.Context, ex *exchange) (outcome string, answer any) {
	defer c.approvals.drop(ex.id)
	timer := time.NewTimer(ex.timeout)
	defer timer.Stop()
	select {
	case answer = <-ex.pending.decided:
		return ApprovalSelected, answer
	case <-ex.turn:
		return ApprovalStopped, nil
	case <-ctx.Done():
		select {
		case <-ex.turn:
			return ApprovalStopped, nil
		default:
		}
		return ApprovalDisconnected, nil
	case <-timer.C:
		return ApprovalTimedOut, nil
	}
}

// settle records how the request ended and streams the resolution when its
// turn is still the live one, then lets endPrompt proceed.
func (c *desktopACPClient) settle(ex *exchange, last PermissionResolution, resolved Update) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turn == ex.turn {
		c.approval.Last = &last
		if c.updates != nil {
			c.updates(resolved)
		}
	}
	c.waiting--
	if c.waiting == 0 && c.settled != nil {
		c.settled.Broadcast()
	}
}

// RequestPermission forwards the adapter's request to the Owner and waits for
// a decision. With no live turn or no way to ask, the request is answered as
// cancelled, which ACP defines as "the user did not respond".
func (c *desktopACPClient) RequestPermission(ctx context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	cancelled := acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}
	kinds := make(map[string]string, len(req.Options))
	for _, option := range req.Options {
		kinds[string(option.OptionId)] = string(option.Kind)
	}
	title, kind := permissionTitle(req.ToolCall)
	ex, ok := c.open(req.SessionId, func(answer any) error {
		if option, isOption := answer.(string); isOption {
			if _, offered := kinds[option]; offered {
				return nil
			}
		}
		return ErrApprovalOption
	}, func(id string, expires time.Time) Update {
		return Update{Permission: &PermissionRequest{
			ID:         id,
			SessionID:  string(req.SessionId),
			ToolCallID: string(req.ToolCall.ToolCallId),
			Title:      title,
			ToolKind:   kind,
			Input:      clip(toolOutput(nil, req.ToolCall.RawInput), toolInputLimit),
			Options:    permissionOptions(req.Options),
			ExpiresAt:  expires,
		}}
	})
	if !ok {
		return cancelled, nil
	}
	outcome, answer := c.await(ctx, ex)
	resolution := PermissionResolution{ID: ex.id, Outcome: outcome}
	if option, isOption := answer.(string); outcome == ApprovalSelected && isOption {
		resolution.OptionID, resolution.OptionKind = option, kinds[option]
	}
	c.settle(ex, resolution, Update{PermissionResolved: &resolution})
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
	if n.Update.UsageUpdate != nil && (c.session == "" || n.SessionId == c.session) {
		c.mergeUsage(*n.Update.UsageUpdate)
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
	Text string
	// Activity is a status line for the Owner, not agent output.
	Activity           string
	ToolID             string
	Label              string
	Status             string
	Output             string
	Usage              *acp.SessionUsageUpdate
	Permission         *PermissionRequest
	PermissionResolved *PermissionResolution
	Decision           *DecisionRequest
	DecisionResolved   *DecisionResolution
}

// mergeUsage keeps the newest context report. Used and Size are the
// occupancy and window as of this update. Cost is the session's cumulative
// cost and is optional: Claude's adapter sends it only with the update at a
// turn's result, and Codex's never, so an update without it keeps the last
// reported cost instead of erasing it.
func (c *desktopACPClient) mergeUsage(update acp.SessionUsageUpdate) {
	if update.Cost != nil {
		c.costFresh = c.promptSession != ""
	} else if c.usage != nil {
		update.Cost = c.usage.Cost
	}
	c.usage = &update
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
	c.session = session
	c.costFresh = false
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

// notify streams a status line to the live turn, if there is one.
func (c *desktopACPClient) notify(activity string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.updates != nil {
		c.updates(Update{Activity: activity})
	}
}

// awaitCommand reports whether the session offers the command. A session
// lists its commands shortly after it starts or resumes, so one that has
// listed none yet is given up to wait; if it still lists none, the command
// is sent and the adapter decides.
func (c *desktopACPClient) awaitCommand(ctx context.Context, name string, wait time.Duration) bool {
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if listed, offered := c.offers(name); listed {
			return offered
		}
		select {
		case <-ctx.Done():
			return false
		case <-deadline.C:
			return true
		case <-tick.C:
		}
	}
}

// offers reports whether any command is listed, and whether name is one.
func (c *desktopACPClient) offers(name string) (listed, offered bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, command := range c.commands {
		if command.Name == name {
			return true, true
		}
	}
	return len(c.commands) > 0, false
}

// metadata returns the session's commands, its latest context report and
// whether that report's cost was reported during the last prompt.
func (c *desktopACPClient) metadata() ([]acp.AvailableCommand, *acp.SessionUsageUpdate, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var usage *acp.SessionUsageUpdate
	if c.usage != nil {
		copied := *c.usage
		usage = &copied
	}
	return append([]acp.AvailableCommand{}, c.commands...), usage, c.costFresh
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
