package chat

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/go-logr/logr"
)

// recordedStream captures the permission cards a turn emits.
type recordedStream struct {
	mu    sync.Mutex
	cards []permissionCard
	seen  chan permissionCard
}

func newRecordedStream() (*recordedStream, *chatStream) {
	r := &recordedStream{seen: make(chan permissionCard, 16)}
	stream := &chatStream{name: "CODEX", emit: func(kind, body string) {
		if kind != "permission" {
			return
		}
		var card permissionCard
		if err := json.Unmarshal([]byte(body), &card); err != nil {
			panic(err)
		}
		r.mu.Lock()
		r.cards = append(r.cards, card)
		r.mu.Unlock()
		r.seen <- card
	}}
	return r, stream
}

func (r *recordedStream) next(t *testing.T) permissionCard {
	t.Helper()
	select {
	case card := <-r.seen:
		return card
	case <-time.After(5 * time.Second):
		t.Fatal("no permission card was emitted")
		return permissionCard{}
	}
}

func newPermissionService() *service {
	return New(Config{}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
}

var editRequest = acpclient.PermissionRequest{
	ToolCallID: "call-1",
	Title:      "Edit files",
	Kind:       "edit",
	Paths:      []string{"/repo/README.md"},
	AllowOnce:  true,
}

func TestPermissionAnswersReachTheAgent(t *testing.T) {
	for _, tc := range []struct {
		name  string
		allow bool
		want  acpclient.PermissionDecision
		state string
	}{
		{name: "allow once", allow: true, want: acpclient.PermissionAllowOnce, state: permissionAllowed},
		{name: "reject", allow: false, want: acpclient.PermissionReject, state: permissionRejected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newPermissionService()
			recorded, stream := newRecordedStream()
			approve := h.approver(context.Background(), "CODEX", stream)
			got := make(chan acpclient.PermissionDecision, 1)
			go func() { got <- approve(context.Background(), editRequest) }()

			pending := recorded.next(t)
			if pending.State != permissionPending || pending.Title != "Edit files" || pending.Kind != "edit" ||
				len(pending.Paths) != 1 || pending.Paths[0] != "/repo/README.md" || pending.ID == "" {
				t.Fatalf("pending card %+v", pending)
			}
			if err := h.AnswerPermission(models.Harness("CLAUDE"), pending.ID, tc.allow); !errors.Is(err, ErrPermissionNotPending) {
				t.Fatalf("an answer for another agent must not count: %v", err)
			}
			if err := h.AnswerPermission(models.HarnessCodex, pending.ID, tc.allow); err != nil {
				t.Fatal(err)
			}
			if decision := <-got; decision != tc.want {
				t.Fatalf("decision %v, want %v", decision, tc.want)
			}
			if final := recorded.next(t); final.ID != pending.ID || final.State != tc.state {
				t.Fatalf("final card %+v", final)
			}
			if err := h.AnswerPermission(models.HarnessCodex, pending.ID, true); !errors.Is(err, ErrPermissionNotPending) {
				t.Fatalf("a second answer must be refused: %v", err)
			}
		})
	}
}

func TestPermissionEndsCancelledWhenNobodyAnswers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cancel func(turn, request context.CancelFunc)
		reason string
	}{
		{name: "the turn stops", cancel: func(turn, _ context.CancelFunc) { turn() }, reason: "turn was stopped"},
		{name: "the agent withdraws", cancel: func(_, request context.CancelFunc) { request() }, reason: "withdrew"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newPermissionService()
			recorded, stream := newRecordedStream()
			turnCtx, cancelTurn := context.WithCancel(context.Background())
			defer cancelTurn()
			requestCtx, cancelRequest := context.WithCancel(context.Background())
			defer cancelRequest()
			approve := h.approver(turnCtx, "CODEX", stream)
			got := make(chan acpclient.PermissionDecision, 1)
			go func() { got <- approve(requestCtx, editRequest) }()

			pending := recorded.next(t)
			tc.cancel(cancelTurn, cancelRequest)
			if decision := <-got; decision != acpclient.PermissionCancelled {
				t.Fatalf("decision %v", decision)
			}
			final := recorded.next(t)
			if final.State != permissionCancelled || !strings.Contains(final.Reason, tc.reason) {
				t.Fatalf("final card %+v", final)
			}
			if err := h.AnswerPermission(models.HarnessCodex, pending.ID, true); !errors.Is(err, ErrPermissionNotPending) {
				t.Fatalf("a late answer must be refused: %v", err)
			}
		})
	}
}

func TestPermissionWithoutAllowOnceIsRefusedWithoutAsking(t *testing.T) {
	h := newPermissionService()
	recorded, stream := newRecordedStream()
	request := editRequest
	request.AllowOnce = false
	if decision := h.approver(context.Background(), "CODEX", stream)(context.Background(), request); decision != acpclient.PermissionCancelled {
		t.Fatalf("decision %v", decision)
	}
	if len(recorded.cards) != 1 || recorded.cards[0].State != permissionRefused {
		t.Fatalf("cards %+v: the Director must never be asked for a standing permission", recorded.cards)
	}
}

// approvingACP asks the turn's Approver once, as an adapter would, and ends the
// turn the way codex-acp does when the answer is not an allow. Like the Pool, it
// reports a request that was not granted.
type approvingACP struct {
	scriptedACP
	answer func(context.Context, acpclient.Approver) acpclient.PermissionDecision
}

func (a *approvingACP) Run(ctx context.Context, req acpclient.Prompt, _ func(acpclient.Update), _ func(acpclient.Start)) (acpclient.Result, error) {
	a.got = req
	if req.Approve == nil {
		return acpclient.Result{}, errors.New("no approver attached to the turn")
	}
	if a.answer(ctx, req.Approve) == acpclient.PermissionAllowOnce {
		return acpclient.Result{StopReason: "end_turn"}, nil
	}
	return acpclient.Result{StopReason: "cancelled", PermissionBlocked: true}, nil
}

func TestRunACPExplainsAPermissionThatWasNotGranted(t *testing.T) {
	adapter := &approvingACP{answer: func(ctx context.Context, approve acpclient.Approver) acpclient.PermissionDecision {
		request := editRequest
		request.AllowOnce = false
		return approve(ctx, request)
	}}
	h := New(Config{}, logr.Discard(), adapter, knowledge.BuildKnowledgeContext).(*service)
	result := h.runACP(context.Background(), acpclient.Prompt{Harness: "CODEX"}, &chatStream{name: "CODEX"}, nil)
	if !strings.Contains(result.Error, "asked for permission and it was not granted") || !strings.Contains(result.Error, "Allow once") {
		t.Fatalf("result error %q", result.Error)
	}
}

func TestRunACPContinuesAfterAllowOnce(t *testing.T) {
	var h *service
	adapter := &approvingACP{}
	h = New(Config{}, logr.Discard(), adapter, knowledge.BuildKnowledgeContext).(*service)
	recorded, stream := newRecordedStream()
	adapter.answer = func(ctx context.Context, approve acpclient.Approver) acpclient.PermissionDecision {
		got := make(chan acpclient.PermissionDecision, 1)
		go func() { got <- approve(context.Background(), editRequest) }()
		card := recorded.next(t)
		if err := h.AnswerPermission(models.HarnessCodex, card.ID, true); err != nil {
			t.Error(err)
		}
		return <-got
	}
	result := h.runACP(context.Background(), acpclient.Prompt{Harness: "CODEX"}, stream, nil)
	if result.Error != "" {
		t.Fatalf("result error %q", result.Error)
	}
}

func TestRunACPDistinguishesADeniedPermissionFromOtherStops(t *testing.T) {
	pool := &scriptedACP{result: acpclient.Result{StopReason: "cancelled"}}
	h := New(Config{}, logr.Discard(), pool, knowledge.BuildKnowledgeContext).(*service)
	run := func(ctx context.Context) string {
		return h.runACP(ctx, acpclient.Prompt{Harness: "CODEX"}, &chatStream{name: "CODEX"}, nil).Error
	}
	if got := run(t.Context()); !strings.Contains(got, "did not report why") || strings.Contains(got, "permission") {
		t.Fatalf("unexplained cancellation: %q", got)
	}
	pool.result.PermissionBlocked = true
	if got := run(t.Context()); !strings.Contains(got, "not granted") {
		t.Fatalf("denied permission: %q", got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := run(ctx); !strings.Contains(got, "cancelled or timed out") || strings.Contains(got, "permission") {
		t.Fatalf("caller cancellation: %q", got)
	}
	pool.result.StopReason = "end_turn"
	if got := run(t.Context()); got != "" {
		t.Fatalf("a turn that finished after a refused request is not an error: %q", got)
	}
}
