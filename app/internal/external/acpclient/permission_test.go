package acpclient

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/go-logr/logr"
)

// codexOptions are the options codex-acp 2.13.0 offers for a file edit.
var codexOptions = []acp.PermissionOption{
	{OptionId: "allow_once", Name: "Yes, proceed", Kind: acp.PermissionOptionKindAllowOnce},
	{OptionId: "allow_for_session", Name: "Yes, and don't ask again for these files", Kind: acp.PermissionOptionKindAllowAlways},
	{OptionId: "cancel", Name: "No, and tell Codex what to do differently", Kind: acp.PermissionOptionKindRejectOnce},
}

// permissionAdapter asks for one permission per prompt, then ends the turn the
// way codex-acp does: end_turn when allowed, cancelled otherwise.
type permissionAdapter struct {
	acp.Agent
	conn    *acp.AgentSideConnection
	options []acp.PermissionOption
	outcome chan acp.RequestPermissionOutcome
	failed  chan error
}

func (a *permissionAdapter) Initialize(context.Context, acp.InitializeRequest) (acp.InitializeResponse, error) {
	return acp.InitializeResponse{ProtocolVersion: acp.ProtocolVersionNumber}, nil
}

func (a *permissionAdapter) Prompt(ctx context.Context, request acp.PromptRequest) (acp.PromptResponse, error) {
	if request.Prompt[0].Text.Text == "read only" {
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	title, kind := "Edit files", acp.ToolKindEdit
	response, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
		SessionId: request.SessionId,
		ToolCall: acp.ToolCallUpdate{
			ToolCallId: "call-1",
			Title:      &title,
			Kind:       &kind,
			Locations:  []acp.ToolCallLocation{{Path: "/repo/README.md"}},
		},
		Options: a.options,
	})
	if err != nil {
		a.failed <- err
		return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
	}
	a.outcome <- response.Outcome
	if response.Outcome.Selected != nil && response.Outcome.Selected.OptionId == "allow_once" {
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
}

func newPermissionPool(t *testing.T, options []acp.PermissionOption) (*Pool, Prompt, *permissionAdapter) {
	t.Helper()
	toAdapter, clientOutput := io.Pipe()
	toClient, adapterOutput := io.Pipe()
	adapter := &permissionAdapter{
		options: options,
		outcome: make(chan acp.RequestPermissionOutcome, 4),
		failed:  make(chan error, 4),
	}
	adapter.conn = acp.NewAgentSideConnection(adapter, adapterOutput, toAdapter)
	client := &desktopACPClient{}
	session := &acpChatSession{
		id:       "session",
		client:   client,
		conn:     acp.NewClientSideConnection(client, clientOutput, toClient),
		shutdown: func() error { return errors.Join(clientOutput.Close(), adapterOutput.Close()) },
	}
	pool := New(time.Minute, logr.Discard())
	prompt := Prompt{
		Harness:      "CODEX",
		NativePath:   "/mock/codex",
		Directory:    t.TempDir(),
		Conversation: "chat",
		Text:         "edit the README",
		FollowUp:     "edit the README",
	}
	key := acpPoolKey(prompt.Harness, prompt.NativePath, prompt.Directory, prompt.Conversation, prompt.Model)
	key += "\x00launch:" + prompt.Launch.Fingerprint()
	pool.sessions = map[string]*acpChatSession{key: session}
	t.Cleanup(func() {
		if err := pool.Close(); err != nil {
			t.Error(err)
		}
	})
	return pool, prompt, adapter
}

func TestPermissionIsAskedPerRequestAndNeverGrantedForTheSession(t *testing.T) {
	cases := []struct {
		name      string
		options   []acp.PermissionOption
		decision  PermissionDecision
		selected  acp.PermissionOptionId
		allowOnce bool
		stop      string
	}{
		{name: "allow once", options: codexOptions, decision: PermissionAllowOnce, selected: "allow_once", allowOnce: true, stop: "end_turn"},
		{name: "reject", options: codexOptions, decision: PermissionReject, selected: "cancel", allowOnce: true, stop: "cancelled"},
		{name: "no answer", options: codexOptions, decision: PermissionCancelled, allowOnce: true, stop: "cancelled"},
		{
			name: "reject always when no single reject exists",
			options: []acp.PermissionOption{
				{OptionId: "allow_once", Kind: acp.PermissionOptionKindAllowOnce},
				{OptionId: "never", Kind: acp.PermissionOptionKindRejectAlways},
			},
			decision: PermissionReject, selected: "never", allowOnce: true, stop: "cancelled",
		},
		{
			name:     "only a standing allow is offered",
			options:  []acp.PermissionOption{{OptionId: "allow_for_session", Kind: acp.PermissionOptionKindAllowAlways}},
			decision: PermissionAllowOnce, stop: "cancelled",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pool, prompt, adapter := newPermissionPool(t, tc.options)
			var asked []PermissionRequest
			prompt.Approve = func(_ context.Context, request PermissionRequest) PermissionDecision {
				asked = append(asked, request)
				return tc.decision
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			result, err := pool.Run(ctx, prompt, nil, nil)
			if err != nil || result.StopReason != tc.stop || result.PermissionBlocked != (tc.stop != "end_turn") {
				t.Fatalf("result %+v, %v", result, err)
			}
			if len(asked) != 1 || asked[0].Title != "Edit files" || asked[0].Kind != "edit" || asked[0].ToolCallID != "call-1" ||
				len(asked[0].Paths) != 1 || asked[0].Paths[0] != "/repo/README.md" || asked[0].AllowOnce != tc.allowOnce {
				t.Fatalf("asked %+v", asked)
			}
			outcome := <-adapter.outcome
			if tc.selected == "" {
				if outcome.Cancelled == nil || outcome.Selected != nil {
					t.Fatalf("outcome %+v, want cancelled", outcome)
				}
				return
			}
			if outcome.Selected == nil || outcome.Selected.OptionId != tc.selected {
				t.Fatalf("outcome %+v, want %s", outcome, tc.selected)
			}
		})
	}
}

func TestPermissionWithoutAnApproverIsRefusedAndScopedToThePrompt(t *testing.T) {
	pool, prompt, adapter := newPermissionPool(t, codexOptions)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	blocked, err := pool.Run(ctx, prompt, nil, nil)
	if err != nil || !blocked.PermissionBlocked || blocked.StopReason != "cancelled" {
		t.Fatalf("expected a refused permission, got %+v, %v", blocked, err)
	}
	if err := <-adapter.failed; err == nil {
		t.Fatal("the adapter must receive an error")
	}
	prompt.FollowUp = "read only"
	next, err := pool.Run(ctx, prompt, nil, nil)
	if err != nil || !next.SessionReused || next.PermissionBlocked || next.StopReason != "end_turn" {
		t.Fatalf("a refused permission carried over to the next turn: %+v, %v", next, err)
	}
}

func TestEachPromptGetsItsOwnApprover(t *testing.T) {
	pool, prompt, _ := newPermissionPool(t, codexOptions)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	first := 0
	prompt.Approve = func(context.Context, PermissionRequest) PermissionDecision { first++; return PermissionAllowOnce }
	if result, err := pool.Run(ctx, prompt, nil, nil); err != nil || result.StopReason != "end_turn" {
		t.Fatalf("first turn %+v, %v", result, err)
	}
	second := 0
	prompt.Approve = func(context.Context, PermissionRequest) PermissionDecision { second++; return PermissionReject }
	if result, err := pool.Run(ctx, prompt, nil, nil); err != nil || result.StopReason != "cancelled" || !result.PermissionBlocked {
		t.Fatalf("second turn %+v, %v", result, err)
	}
	if first != 1 || second != 1 {
		t.Fatalf("approvers asked %d and %d times: an earlier answer must not carry over", first, second)
	}
}

func TestRequestOutsideAPromptIsRefused(t *testing.T) {
	client := &desktopACPClient{}
	client.beginPrompt("session", nil, func(context.Context, PermissionRequest) PermissionDecision { return PermissionAllowOnce })
	_, err := client.RequestPermission(t.Context(), acp.RequestPermissionRequest{SessionId: "other", Options: codexOptions})
	if !errors.Is(err, ErrApprovalUnavailable) {
		t.Fatalf("a request for another session must be refused, got %v", err)
	}
	if client.endPrompt() {
		t.Fatal("another session's request must not mark this prompt")
	}
	if _, err := client.RequestPermission(t.Context(), acp.RequestPermissionRequest{SessionId: "session", Options: codexOptions}); !errors.Is(err, ErrApprovalUnavailable) {
		t.Fatalf("a request after the prompt ended must be refused, got %v", err)
	}
}
