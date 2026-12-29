package acpclient

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// claudeSchema is the form claude-agent-acp builds for AskUserQuestion with
// one single-choice and one multi-choice question, each with a free-text
// "Other" companion.
func claudeSchema() acp.UnstableElicitationSchema {
	choice := func(values ...string) []any {
		options := make([]any, 0, len(values))
		for _, value := range values {
			options = append(options, map[string]any{"const": value, "title": value, "description": value + " option"})
		}
		return options
	}
	other := func(prompt string) map[string]any {
		return map[string]any{"type": "string", "title": "Other", "description": prompt}
	}
	return acp.UnstableElicitationSchema{Properties: map[string]any{
		"question_0":        map[string]any{"type": "string", "title": "Approach", "description": "Which approach?", "oneOf": choice("Fast", "Safe")},
		"question_0_custom": other("Type your own answer"),
		"question_1":        map[string]any{"type": "array", "title": "Checks", "description": "Which checks?", "items": map[string]any{"anyOf": choice("Unit", "Race", "E2E")}},
		"question_1_custom": other("Add to your selection"),
		"question_10":       map[string]any{"type": "boolean", "title": "Tell the team"},
	}}
}

// askQuestions raises a form the way the adapters do and reports the Owner's
// reply as the agent's message, so tests prove what reached the adapter.
func (a *approvalAdapter) askQuestions(ctx context.Context, session acp.SessionId, text string) (acp.PromptResponse, error) {
	schema := claudeSchema()
	if text == "ask unsupported" {
		schema = acp.UnstableElicitationSchema{Properties: map[string]any{"nested": map[string]any{"type": "object"}}}
	}
	response, err := a.conn.UnstableCreateElicitation(ctx, acp.UnstableCreateElicitationRequest{Form: &acp.UnstableCreateElicitationForm{
		Mode: "form", Message: "Please answer the following questions.", RequestedSchema: schema,
	}})
	if err != nil {
		return acp.PromptResponse{}, err
	}
	reply := "cancel"
	switch {
	case response.Accept != nil:
		content, _ := json.Marshal(response.Accept.Content)
		reply = "accept " + string(content)
	case response.Decline != nil:
		reply = "decline"
	}
	notification := acp.SessionNotification{SessionId: session, Update: acp.UpdateAgentMessageText(reply)}
	if err := a.conn.SessionUpdate(ctx, notification); err != nil {
		return acp.PromptResponse{}, err
	}
	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
}

func (h *approvalHarness) nextForm(t *testing.T) DecisionRequest {
	t.Helper()
	select {
	case form := <-h.forms:
		return form
	case <-time.After(5 * time.Second):
		t.Fatal("no form reached the Owner")
		return DecisionRequest{}
	}
}

func (h *approvalHarness) said() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.text.String()
}

func TestADecisionReachesTheAdapterAndTheTurnContinues(t *testing.T) {
	pool := newApprovalPool(t)
	h := newApprovalHarness(t, pool, "agent:1")
	done := h.start(t.Context(), "ask")
	form := h.nextForm(t)
	if form.Message != "Please answer the following questions." || len(form.Fields) != 3 || time.Until(form.ExpiresAt) <= 0 {
		t.Fatalf("form = %+v", form)
	}
	answer := DecisionAnswer{Action: DecisionAccept, Values: map[string][]string{"question_0": {"Safe"}, "question_0_custom": {"carefully"}, "question_1": {"Race"}}}
	if err := pool.RespondDecision("agent:1", form.ID, answer); err != nil {
		t.Fatal(err)
	}
	outcome := wait(t, done)
	if outcome.err != nil || outcome.result.StopReason != "end_turn" {
		t.Fatalf("turn = %+v %v", outcome.result, outcome.err)
	}
	if want := `accept {"question_0":"Safe","question_0_custom":"carefully","question_1":["Race"]}`; h.said() != want {
		t.Fatalf("adapter received %q, want %q", h.said(), want)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.formsDone) != 1 || h.formsDone[0].Outcome != ApprovalSelected || h.formsDone[0].Action != DecisionAccept {
		t.Fatalf("resolution not streamed: %+v", h.formsDone)
	}
}

func TestDecliningAFormIsDeliveredAsDecline(t *testing.T) {
	pool := newApprovalPool(t)
	h := newApprovalHarness(t, pool, "agent:1")
	done := h.start(t.Context(), "ask")
	form := h.nextForm(t)
	if err := pool.RespondDecision("agent:1", form.ID, DecisionAnswer{Action: DecisionDecline}); err != nil {
		t.Fatal(err)
	}
	if outcome := wait(t, done); outcome.err != nil || h.said() != "decline" {
		t.Fatalf("turn = %+v %v, adapter received %q", outcome.result, outcome.err, h.said())
	}
}

func TestInvalidForeignStaleAndMismatchedAnswersAreRefused(t *testing.T) {
	pool := newApprovalPool(t)
	h := newApprovalHarness(t, pool, "agent:1")
	done := h.start(t.Context(), "ask")
	form := h.nextForm(t)
	good := DecisionAnswer{Action: DecisionAccept, Values: map[string][]string{"question_0": {"Fast"}}}
	if err := pool.RespondDecision("agent:2", form.ID, good); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("another conversation answered the form: %v", err)
	}
	if err := pool.RespondDecision("agent:1", form.ID, DecisionAnswer{Action: DecisionAccept, Values: map[string][]string{"question_0": {"Reckless"}}}); !errors.Is(err, ErrDecisionAnswer) {
		t.Fatalf("a choice the adapter did not offer was accepted: %v", err)
	}
	if err := pool.RespondPermission("agent:1", form.ID, "allow"); !errors.Is(err, ErrDecisionAnswer) {
		t.Fatalf("a permission option answered a form: %v", err)
	}
	for name, bad := range map[string]DecisionAnswer{
		"unknown action": {Action: "approve"},
		"unknown field":  {Action: DecisionAccept, Values: map[string][]string{"other": {"x"}}},
		"two choices":    {Action: DecisionAccept, Values: map[string][]string{"question_0": {"Fast", "Safe"}}},
		"bad boolean":    {Action: DecisionAccept, Values: map[string][]string{"question_10": {"yes"}}},
	} {
		if err := pool.RespondDecision("agent:1", form.ID, bad); !errors.Is(err, ErrDecisionAnswer) {
			t.Fatalf("%s was accepted: %v", name, err)
		}
	}
	if err := pool.RespondDecision("agent:1", "unknown", good); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("an unknown form was accepted: %v", err)
	}
	if err := pool.RespondDecision("agent:1", form.ID, good); err != nil {
		t.Fatalf("the form should still be pending after refused answers: %v", err)
	}
	if err := pool.RespondDecision("agent:1", form.ID, good); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("a duplicate answer was accepted: %v", err)
	}
	wait(t, done)
	if err := pool.RespondDecision("agent:1", form.ID, good); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("a stale answer was accepted after the turn: %v", err)
	}
}

func TestADecisionAnswerCannotAnswerAPermissionRequest(t *testing.T) {
	pool := newApprovalPool(t)
	h := newApprovalHarness(t, pool, "agent:1")
	done := h.start(t.Context(), "edit")
	request := h.next(t)
	if err := pool.RespondDecision("agent:1", request.ID, DecisionAnswer{Action: DecisionDecline}); !errors.Is(err, ErrDecisionAnswer) && !errors.Is(err, ErrApprovalOption) {
		t.Fatalf("a form answer approved a permission request: %v", err)
	}
	if err := pool.RespondPermission("agent:1", request.ID, "reject"); err != nil {
		t.Fatal(err)
	}
	wait(t, done)
}

func TestStopTimeoutAndDisconnectCancelAPendingForm(t *testing.T) {
	t.Run("stop", func(t *testing.T) {
		pool := newApprovalPool(t)
		h := newApprovalHarness(t, pool, "agent:1")
		ctx, cancel := context.WithCancel(t.Context())
		done := h.start(ctx, "ask")
		form := h.nextForm(t)
		cancel()
		outcome := wait(t, done)
		if outcome.err == nil || outcome.result.Approval.Last == nil || outcome.result.Approval.Last.Outcome != ApprovalStopped {
			t.Fatalf("stop not recorded: %+v %v", outcome.result.Approval, outcome.err)
		}
		if err := pool.RespondDecision("agent:1", form.ID, DecisionAnswer{Action: DecisionDecline}); !errors.Is(err, ErrApprovalNotPending) {
			t.Fatalf("a stopped form still accepts answers: %v", err)
		}
		waitFor(t, func() bool { return pool.approvals.count() == 0 })
	})
	t.Run("timeout", func(t *testing.T) {
		pool := newApprovalPool(t)
		pool.SetApprovalTimeout(50 * time.Millisecond)
		h := newApprovalHarness(t, pool, "agent:1")
		done := h.start(t.Context(), "ask")
		h.nextForm(t)
		outcome := wait(t, done)
		if outcome.err != nil || outcome.result.Approval.Last.Outcome != ApprovalTimedOut || h.said() != "cancel" {
			t.Fatalf("timeout not reported: %+v %v %q", outcome.result, outcome.err, h.said())
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		if len(h.formsDone) != 1 || h.formsDone[0].Outcome != ApprovalTimedOut {
			t.Fatalf("resolution not streamed: %+v", h.formsDone)
		}
	})
	t.Run("disconnect", func(t *testing.T) {
		pool := newApprovalPool(t)
		h := newApprovalHarness(t, pool, "agent:1")
		done := h.start(t.Context(), "ask")
		h.nextForm(t)
		if err := h.closer(); err != nil {
			t.Fatal(err)
		}
		if outcome := wait(t, done); outcome.err == nil {
			t.Fatal("a lost adapter must fail the turn")
		}
		waitFor(t, func() bool { return pool.approvals.count() == 0 })
	})
}

func TestConcurrentConversationsAnswerTheirOwnForms(t *testing.T) {
	pool := newApprovalPool(t)
	first, second := newApprovalHarness(t, pool, "agent:1"), newApprovalHarness(t, pool, "agent:2")
	firstDone, secondDone := first.start(t.Context(), "ask"), second.start(t.Context(), "ask")
	a, b := first.nextForm(t), second.nextForm(t)
	if err := pool.RespondDecision("agent:1", b.ID, DecisionAnswer{Action: DecisionDecline}); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("a conversation answered another's form: %v", err)
	}
	if err := pool.RespondDecision("agent:2", b.ID, DecisionAnswer{Action: DecisionDecline}); err != nil {
		t.Fatal(err)
	}
	if err := pool.RespondDecision("agent:1", a.ID, DecisionAnswer{Action: DecisionAccept, Values: map[string][]string{"question_0": {"Fast"}}}); err != nil {
		t.Fatal(err)
	}
	wait(t, firstDone)
	wait(t, secondDone)
	if !strings.HasPrefix(first.said(), "accept ") || second.said() != "decline" {
		t.Fatalf("answers crossed: %q / %q", first.said(), second.said())
	}
}

func TestAFormThatCannotBeShownOrAskedIsCancelledWithoutWaiting(t *testing.T) {
	t.Run("unsupported schema", func(t *testing.T) {
		pool := newApprovalPool(t)
		h := newApprovalHarness(t, pool, "agent:1")
		outcome := wait(t, h.start(t.Context(), "ask unsupported"))
		if outcome.err != nil || h.said() != "cancel" || pool.approvals.count() != 0 {
			t.Fatalf("turn = %+v %v %q", outcome.result, outcome.err, h.said())
		}
		select {
		case form := <-h.forms:
			t.Fatalf("an unshowable form reached the Owner: %+v", form)
		default:
		}
	})
	t.Run("no approval scope", func(t *testing.T) {
		pool := newApprovalPool(t)
		h := newApprovalHarness(t, pool, "")
		outcome := wait(t, h.start(t.Context(), "ask"))
		if outcome.err != nil || h.said() != "cancel" || outcome.result.Approval.Last == nil || outcome.result.Approval.Last.Outcome != ApprovalUnattended {
			t.Fatalf("turn = %+v %v %q", outcome.result, outcome.err, h.said())
		}
	})
}

// confirm asks in scope while a turn waits there on another request, the way
// a command the agent runs does.
func confirm(pool *Pool, scope string) <-chan DecisionResolution {
	done := make(chan DecisionResolution, 1)
	go func() {
		resolution, err := pool.Confirm(context.Background(), scope, "Close 1 issue", "AEP-1 moves to Done.")
		if err != nil {
			resolution.Outcome = err.Error()
		}
		done <- resolution
	}()
	return done
}

func TestAConfirmationIsAnsweredOnceByItsOwnConversation(t *testing.T) {
	for action, approved := range map[string]bool{DecisionAccept: true, DecisionDecline: false} {
		pool := newApprovalPool(t)
		h := newApprovalHarness(t, pool, "chat:1")
		turn := h.start(context.Background(), "edit")
		held := h.next(t)
		answer := confirm(pool, "chat:1")
		form := h.nextForm(t)
		if !form.Confirm || form.Title != "Close 1 issue" || form.Message != "AEP-1 moves to Done." || len(form.Fields) != 0 {
			t.Fatalf("card = %+v", form)
		}
		reply := DecisionAnswer{Action: action}
		if err := pool.RespondDecision("chat:2", form.ID, reply); !errors.Is(err, ErrApprovalNotPending) {
			t.Fatalf("another conversation = %v", err)
		}
		if err := pool.RespondDecision("chat:1", form.ID, DecisionAnswer{Action: action, Values: map[string][]string{"scope": {"all"}}}); action == DecisionAccept && !errors.Is(err, ErrDecisionAnswer) {
			t.Fatalf("an answer with values = %v", err)
		}
		if action == DecisionAccept {
			if err := pool.RespondDecision("chat:1", form.ID, reply); err != nil {
				t.Fatal(err)
			}
		}
		if got := <-answer; got.Approved() != approved || got.ID != form.ID || !got.Confirm {
			t.Fatalf("%s = %+v", action, got)
		}
		if err := pool.RespondDecision("chat:1", form.ID, reply); !errors.Is(err, ErrApprovalNotPending) {
			t.Fatalf("a second answer = %v", err)
		}
		if err := pool.RespondPermission("chat:1", held.ID, held.Options[0].ID); err != nil {
			t.Fatal(err)
		}
		if outcome := wait(t, turn); outcome.err != nil {
			t.Fatal(outcome.err)
		}
	}
}

func TestAConfirmationNeedsALiveTurnAndEndsUnapprovedWithIt(t *testing.T) {
	pool := newApprovalPool(t)
	if _, err := pool.Confirm(context.Background(), "chat:1", "t", "m"); !errors.Is(err, ErrNoLiveTurn) {
		t.Fatalf("without a turn = %v", err)
	}
	h := newApprovalHarness(t, pool, "chat:1")
	ctx, stop := context.WithCancel(context.Background())
	turn := h.start(ctx, "edit")
	h.next(t)
	answer := confirm(pool, "chat:1")
	form := h.nextForm(t)
	stop()
	if got := <-answer; got.Approved() || got.Outcome != ApprovalStopped {
		t.Fatalf("a stopped turn = %+v", got)
	}
	wait(t, turn)
	if err := pool.RespondDecision("chat:1", form.ID, DecisionAnswer{Action: DecisionAccept}); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("an answer after the turn = %v", err)
	}
}
