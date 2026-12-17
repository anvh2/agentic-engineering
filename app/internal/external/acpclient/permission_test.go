package acpclient

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/go-logr/logr"
)

// approvalAdapter asks for permission the way claude-agent-acp and codex-acp
// do and reports what it received, so tests prove the decision reached it.
type approvalAdapter struct {
	acp.Agent
	conn *acp.AgentSideConnection
}

func (a *approvalAdapter) Cancel(context.Context, acp.CancelNotification) error { return nil }

func (a *approvalAdapter) ask(ctx context.Context, session acp.SessionId, call string) (acp.RequestPermissionResponse, error) {
	title := "Edit README.md"
	kind := acp.ToolKindEdit
	return a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
		SessionId: session,
		ToolCall:  acp.ToolCallUpdate{ToolCallId: acp.ToolCallId(call), Title: &title, Kind: &kind, RawInput: map[string]any{"path": "README.md"}},
		Options: []acp.PermissionOption{
			{OptionId: "allow", Name: "Allow once", Kind: acp.PermissionOptionKindAllowOnce},
			{OptionId: "always", Name: "Always allow", Kind: acp.PermissionOptionKindAllowAlways},
			{OptionId: "reject", Name: "Reject", Kind: acp.PermissionOptionKindRejectOnce},
		},
	})
}

func (a *approvalAdapter) Prompt(ctx context.Context, request acp.PromptRequest) (acp.PromptResponse, error) {
	text := request.Prompt[0].Text.Text
	if strings.HasPrefix(text, "ask") {
		return a.askQuestions(ctx, request.SessionId, text)
	}
	calls := []string{"write"}
	if text == "edit twice" {
		calls = []string{"write-1", "write-2"}
	}
	var replies []string
	for _, call := range calls {
		response, err := a.ask(ctx, request.SessionId, call)
		if err != nil {
			return acp.PromptResponse{}, err
		}
		switch {
		case response.Outcome.Cancelled != nil:
			return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
		case response.Outcome.Selected.OptionId == "reject":
			replies = append(replies, call+":declined")
		default:
			replies = append(replies, call+":edited")
		}
	}
	notification := acp.SessionNotification{SessionId: request.SessionId, Update: acp.UpdateAgentMessageText(strings.Join(replies, ","))}
	if err := a.conn.SessionUpdate(ctx, notification); err != nil {
		return acp.PromptResponse{}, err
	}
	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
}

type approvalHarness struct {
	pool    *Pool
	prompt  Prompt
	session *acpChatSession
	closer  func() error

	mu       sync.Mutex
	text     strings.Builder
	requests chan PermissionRequest
	resolved []PermissionResolution

	forms     chan DecisionRequest
	formsDone []DecisionResolution
}

func newApprovalHarness(t *testing.T, pool *Pool, scope string) *approvalHarness {
	t.Helper()
	toAdapter, clientOutput := io.Pipe()
	toClient, adapterOutput := io.Pipe()
	adapter := &approvalAdapter{}
	adapter.conn = acp.NewAgentSideConnection(adapter, adapterOutput, toAdapter)
	client := &desktopACPClient{}
	h := &approvalHarness{pool: pool, requests: make(chan PermissionRequest, 4), forms: make(chan DecisionRequest, 4)}
	h.closer = func() error { return errors.Join(clientOutput.Close(), adapterOutput.Close()) }
	h.session = &acpChatSession{
		id:       acp.SessionId("session-" + scope),
		client:   client,
		conn:     acp.NewClientSideConnection(client, clientOutput, toClient),
		shutdown: h.closer,
	}
	h.prompt = Prompt{
		Harness:       "CODEX",
		NativePath:    "/mock/codex",
		Directory:     t.TempDir(),
		Conversation:  "chat-" + scope,
		Text:          "edit",
		ApprovalScope: scope,
	}
	key := acpPoolKey(h.prompt.Harness, h.prompt.NativePath, h.prompt.Directory, h.prompt.Conversation, h.prompt.Model)
	key += "\x00launch:" + h.prompt.Launch.Fingerprint()
	pool.mu.Lock()
	if pool.sessions == nil {
		pool.sessions = map[string]*acpChatSession{}
	}
	pool.sessions[key] = h.session
	pool.mu.Unlock()
	return h
}

func (h *approvalHarness) emit(update Update) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.text.WriteString(update.Text)
	if update.Permission != nil {
		h.requests <- *update.Permission
	}
	if update.PermissionResolved != nil {
		h.resolved = append(h.resolved, *update.PermissionResolved)
	}
	if update.Decision != nil {
		h.forms <- *update.Decision
	}
	if update.DecisionResolved != nil {
		h.formsDone = append(h.formsDone, *update.DecisionResolved)
	}
}

type runOutcome struct {
	result Result
	err    error
}

func (h *approvalHarness) start(ctx context.Context, text string) <-chan runOutcome {
	prompt := h.prompt
	prompt.Text = text
	done := make(chan runOutcome, 1)
	go func() {
		result, err := h.pool.Run(ctx, prompt, h.emit, nil)
		done <- runOutcome{result, err}
	}()
	return done
}

func (h *approvalHarness) next(t *testing.T) PermissionRequest {
	t.Helper()
	select {
	case request := <-h.requests:
		return request
	case <-time.After(5 * time.Second):
		t.Fatal("no permission request reached the Owner")
		return PermissionRequest{}
	}
}

func wait(t *testing.T, done <-chan runOutcome) runOutcome {
	t.Helper()
	select {
	case outcome := <-done:
		return outcome
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not finish")
		return runOutcome{}
	}
}

func newApprovalPool(t *testing.T) *Pool {
	t.Helper()
	pool := New(time.Minute, logr.Discard())
	t.Cleanup(func() {
		if err := pool.Close(); err != nil {
			t.Error(err)
		}
	})
	return pool
}

func TestApprovalReachesTheAdapterAndTheTurnContinues(t *testing.T) {
	pool := newApprovalPool(t)
	h := newApprovalHarness(t, pool, "agent:1")
	done := h.start(t.Context(), "edit")
	request := h.next(t)
	if request.Title != "Edit README.md" || request.ToolKind != "edit" || len(request.Options) != 3 || !strings.Contains(request.Input, "README.md") {
		t.Fatalf("request lost the adapter's details: %+v", request)
	}
	if request.Options[0].ID != "allow" || request.Options[2].Kind != "reject_once" {
		t.Fatalf("options must be the adapter's own: %+v", request.Options)
	}
	if err := pool.RespondPermission("agent:1", request.ID, "allow"); err != nil {
		t.Fatal(err)
	}
	outcome := wait(t, done)
	if outcome.err != nil || outcome.result.StopReason != "end_turn" {
		t.Fatalf("turn did not continue after approval: %+v %v", outcome.result, outcome.err)
	}
	last := outcome.result.Approval.Last
	if outcome.result.Approval.Requested != 1 || last == nil || last.Outcome != ApprovalSelected || last.OptionID != "allow" || last.Rejected() {
		t.Fatalf("approval summary wrong: %+v", outcome.result.Approval)
	}
	if got := h.text.String(); got != "write:edited" {
		t.Fatalf("adapter reply = %q", got)
	}
	if pool.approvals.count() != 0 {
		t.Fatal("pending approval leaked")
	}
}

func TestRejectionIsDeliveredAsTheAdaptersRejectOption(t *testing.T) {
	pool := newApprovalPool(t)
	h := newApprovalHarness(t, pool, "agent:1")
	done := h.start(t.Context(), "edit")
	request := h.next(t)
	if err := pool.RespondPermission("agent:1", request.ID, "reject"); err != nil {
		t.Fatal(err)
	}
	outcome := wait(t, done)
	if outcome.err != nil || !outcome.result.Approval.Last.Rejected() || h.text.String() != "write:declined" {
		t.Fatalf("rejection not delivered: %+v %v %q", outcome.result, outcome.err, h.text.String())
	}
}

func TestDuplicateInvalidStaleAndForeignDecisionsAreRefused(t *testing.T) {
	pool := newApprovalPool(t)
	h := newApprovalHarness(t, pool, "agent:1")
	done := h.start(t.Context(), "edit")
	request := h.next(t)
	if err := pool.RespondPermission("agent:2", request.ID, "allow"); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("another conversation answered the request: %v", err)
	}
	if err := pool.RespondPermission("agent:1", request.ID, "approve-everything"); !errors.Is(err, ErrApprovalOption) {
		t.Fatalf("an option the adapter did not offer was accepted: %v", err)
	}
	if err := pool.RespondPermission("agent:1", "unknown", "allow"); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("an unknown request was accepted: %v", err)
	}
	if err := pool.RespondPermission("agent:1", request.ID, "allow"); err != nil {
		t.Fatalf("the request should still be pending after refused decisions: %v", err)
	}
	if err := pool.RespondPermission("agent:1", request.ID, "reject"); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("a duplicate decision was accepted: %v", err)
	}
	outcome := wait(t, done)
	if outcome.err != nil || outcome.result.Approval.Last.OptionID != "allow" {
		t.Fatalf("first decision must win: %+v %v", outcome.result, outcome.err)
	}
	if err := pool.RespondPermission("agent:1", request.ID, "allow"); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("a stale decision was accepted after the turn: %v", err)
	}
}

func TestStopWhileWaitingCancelsThePendingRequest(t *testing.T) {
	pool := newApprovalPool(t)
	h := newApprovalHarness(t, pool, "agent:1")
	ctx, cancel := context.WithCancel(t.Context())
	done := h.start(ctx, "edit")
	request := h.next(t)
	cancel()
	outcome := wait(t, done)
	if outcome.err == nil {
		t.Fatal("a stopped turn must report an error")
	}
	if last := outcome.result.Approval.Last; last == nil || last.Outcome != ApprovalStopped {
		t.Fatalf("stop not recorded: %+v", outcome.result.Approval)
	}
	if err := pool.RespondPermission("agent:1", request.ID, "allow"); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("a stopped request still accepts decisions: %v", err)
	}
	waitFor(t, func() bool { return pool.approvals.count() == 0 })
}

func TestUnansweredRequestTimesOutAndTheTurnStops(t *testing.T) {
	pool := newApprovalPool(t)
	pool.SetApprovalTimeout(50 * time.Millisecond)
	h := newApprovalHarness(t, pool, "agent:1")
	done := h.start(t.Context(), "edit")
	request := h.next(t)
	if time.Until(request.ExpiresAt) > time.Second {
		t.Fatalf("expiry not reported: %v", request.ExpiresAt)
	}
	outcome := wait(t, done)
	if outcome.err != nil || outcome.result.StopReason != "cancelled" || outcome.result.Approval.Last.Outcome != ApprovalTimedOut {
		t.Fatalf("timeout not reported: %+v %v", outcome.result, outcome.err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.resolved) != 1 || h.resolved[0].Outcome != ApprovalTimedOut {
		t.Fatalf("resolution not streamed: %+v", h.resolved)
	}
}

func TestDisconnectWhileWaitingReleasesTheRequest(t *testing.T) {
	pool := newApprovalPool(t)
	h := newApprovalHarness(t, pool, "agent:1")
	done := h.start(t.Context(), "edit")
	h.next(t)
	if err := h.closer(); err != nil {
		t.Fatal(err)
	}
	outcome := wait(t, done)
	if outcome.err == nil {
		t.Fatal("a lost adapter must fail the turn")
	}
	waitFor(t, func() bool { return pool.approvals.count() == 0 })
}

func TestConcurrentConversationsAreAnsweredIndependently(t *testing.T) {
	pool := newApprovalPool(t)
	first := newApprovalHarness(t, pool, "agent:1")
	second := newApprovalHarness(t, pool, "agent:2")
	firstDone := first.start(t.Context(), "edit twice")
	secondDone := second.start(t.Context(), "edit")
	a := first.next(t)
	b := second.next(t)
	if err := pool.RespondPermission("agent:1", b.ID, "allow"); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("cross-conversation decision accepted: %v", err)
	}
	if err := pool.RespondPermission("agent:2", b.ID, "reject"); err != nil {
		t.Fatal(err)
	}
	if err := pool.RespondPermission("agent:1", a.ID, "allow"); err != nil {
		t.Fatal(err)
	}
	a2 := first.next(t)
	if a2.ID == a.ID || a2.ToolCallID != "write-2" {
		t.Fatalf("second request reused the first: %+v", a2)
	}
	if err := pool.RespondPermission("agent:1", a2.ID, "reject"); err != nil {
		t.Fatal(err)
	}
	if outcome := wait(t, firstDone); outcome.err != nil || first.text.String() != "write-1:edited,write-2:declined" || outcome.result.Approval.Requested != 2 {
		t.Fatalf("first conversation: %+v %v %q", outcome.result, outcome.err, first.text.String())
	}
	if outcome := wait(t, secondDone); outcome.err != nil || second.text.String() != "write:declined" {
		t.Fatalf("second conversation: %+v %v %q", outcome.result, outcome.err, second.text.String())
	}
}

func TestTurnWithoutApprovalScopeNeverWaits(t *testing.T) {
	pool := newApprovalPool(t)
	h := newApprovalHarness(t, pool, "")
	outcome := wait(t, h.start(t.Context(), "edit"))
	if outcome.err != nil || outcome.result.StopReason != "cancelled" || outcome.result.Approval.Last.Outcome != ApprovalUnattended {
		t.Fatalf("unattended request must be cancelled at once: %+v %v", outcome.result, outcome.err)
	}
	if len(h.requests) != 0 {
		t.Fatal("an unattended request was shown to the Owner")
	}
}

func TestClipKeepsRunesWhole(t *testing.T) {
	if got := clip("ééé", 3); got != "é …" {
		t.Fatalf("clip = %q", got)
	}
	if got := clip("short", 10); got != "short" {
		t.Fatalf("clip = %q", got)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
