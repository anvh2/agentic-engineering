package chat

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// permissionWait bounds how long one request waits for the Director. No answer
// refuses the request; the turn's own timeout still applies on top.
const permissionWait = 10 * time.Minute

// ErrPermissionNotPending is returned for an answer to a request that was already
// answered, withdrawn by the agent, or ended with its turn.
var ErrPermissionNotPending = errors.New("this permission request is no longer waiting for an answer")

// Permission card states sent to the UI.
const (
	permissionPending   = "pending"
	permissionAllowed   = "allowed"
	permissionRejected  = "rejected"
	permissionCancelled = "cancelled"
	permissionRefused   = "refused"
)

type permissionCard struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Kind   string   `json:"kind,omitempty"`
	Paths  []string `json:"paths,omitempty"`
	State  string   `json:"state"`
	Reason string   `json:"reason,omitempty"`
}

type permissionKey struct {
	harness models.Harness
	id      string
}

// approver returns the Approver for one Chat turn: each native request becomes a
// card the Director answers once (allow once or reject). Nothing is remembered
// between requests, and the native sandbox is never changed.
func (h *service) approver(ctx context.Context, harness string, stream *chatStream) acpclient.Approver {
	return func(requestCtx context.Context, req acpclient.PermissionRequest) acpclient.PermissionDecision {
		card := permissionCard{
			ID:    strconv.FormatUint(h.permissionSeq.Add(1), 10),
			Title: req.Title,
			Kind:  req.Kind,
			Paths: req.Paths,
			State: permissionPending,
		}
		h.log.Info("ACP permission requested", "harness", harness, "request", card.ID, "tool_call", req.ToolCallID,
			"kind", req.Kind, "title", req.Title, "paths", req.Paths, "allow_once_offered", req.AllowOnce)
		decision, reason := acpclient.PermissionCancelled, ""
		if req.AllowOnce {
			decision, reason = h.awaitPermission(ctx, requestCtx, models.Harness(harness), card, stream)
		} else {
			reason = "the agent offered no allow-once option; Chat never grants a standing permission"
		}
		switch decision {
		case acpclient.PermissionAllowOnce:
			card.State = permissionAllowed
		case acpclient.PermissionReject:
			card.State = permissionRejected
		default:
			card.State = permissionCancelled
			if !req.AllowOnce {
				card.State = permissionRefused
			}
		}
		card.Reason = reason
		stream.permission(card)
		h.log.Info("ACP permission answered", "harness", harness, "request", card.ID, "tool_call", req.ToolCallID,
			"decision", decision.String(), "reason", reason)
		return decision
	}
}

func (h *service) awaitPermission(ctx, requestCtx context.Context, harness models.Harness, card permissionCard, stream *chatStream) (acpclient.PermissionDecision, string) {
	key := permissionKey{harness: harness, id: card.ID}
	answer := make(chan acpclient.PermissionDecision, 1)
	h.permissionMu.Lock()
	if h.permissions == nil {
		h.permissions = map[permissionKey]chan acpclient.PermissionDecision{}
	}
	h.permissions[key] = answer
	h.permissionMu.Unlock()
	defer func() {
		h.permissionMu.Lock()
		delete(h.permissions, key)
		h.permissionMu.Unlock()
	}()
	stream.permission(card)
	timer := time.NewTimer(permissionWait)
	defer timer.Stop()
	select {
	case decision := <-answer:
		return decision, "answered by the Director"
	case <-ctx.Done():
		return acpclient.PermissionCancelled, "the turn was stopped or timed out before an answer"
	case <-requestCtx.Done():
		return acpclient.PermissionCancelled, "the agent withdrew the request"
	case <-timer.C:
		return acpclient.PermissionCancelled, "no answer within " + permissionWait.String()
	}
}

// AnswerPermission records the Director's answer to one pending request.
func (h *service) AnswerPermission(harness models.Harness, id string, allow bool) error {
	decision := acpclient.PermissionReject
	if allow {
		decision = acpclient.PermissionAllowOnce
	}
	key := permissionKey{harness: harness, id: id}
	h.permissionMu.Lock()
	answer := h.permissions[key]
	delete(h.permissions, key)
	h.permissionMu.Unlock()
	if answer == nil {
		return ErrPermissionNotPending
	}
	answer <- decision
	return nil
}
