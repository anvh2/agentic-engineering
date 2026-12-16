package acpclient

import (
	"context"
	"errors"

	"github.com/coder/acp-go-sdk"
)

// ErrApprovalUnavailable is returned to the adapter when no Director is attached
// to the turn (for example the startup probe). The adapter treats it as a refusal.
var ErrApprovalUnavailable = errors.New("permission requires explicit approval; no Director is attached to this turn")

// PermissionRequest is one native permission request, as shown to the Director.
type PermissionRequest struct {
	ToolCallID string
	Title      string
	Kind       string
	Paths      []string
	// AllowOnce is false when the adapter offers no single-use approval. Such a
	// request is refused without asking: Chat never grants a standing permission.
	AllowOnce bool
}

// PermissionDecision is the Director's answer to one request.
type PermissionDecision int

const (
	// PermissionCancelled covers no answer: the turn was stopped, timed out or closed.
	PermissionCancelled PermissionDecision = iota
	PermissionAllowOnce
	PermissionReject
)

func (d PermissionDecision) String() string {
	switch d {
	case PermissionAllowOnce:
		return "allowed once"
	case PermissionReject:
		return "rejected"
	default:
		return "cancelled"
	}
}

// Approver asks the Director about one request and blocks until they answer or
// ctx ends. It must return PermissionCancelled when ctx ends first.
type Approver func(context.Context, PermissionRequest) PermissionDecision

// RequestPermission forwards each native request of the running prompt to its
// Approver. A request outside a prompt, or with no Approver (the startup probe),
// is refused. It only
// ever selects a single-use allow or a reject option, so the native sandbox and
// approval policy stay exactly as the adapter configured them.
func (c *desktopACPClient) RequestPermission(ctx context.Context, r acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	approve, current := c.permissionTarget(r.SessionId)
	if approve == nil {
		if current {
			c.recordBlocked(r.SessionId)
		}
		return acp.RequestPermissionResponse{}, ErrApprovalUnavailable
	}
	allow, reject := permissionOptions(r.Options)
	request := describePermission(r.ToolCall)
	request.AllowOnce = allow != ""
	decision := approve(ctx, request)
	if decision != PermissionAllowOnce || allow == "" {
		c.recordBlocked(r.SessionId)
	}
	switch {
	case decision == PermissionAllowOnce && allow != "":
		return selectedPermission(allow), nil
	case decision == PermissionReject && reject != "":
		return selectedPermission(reject), nil
	default:
		return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, nil
	}
}

func selectedPermission(id acp.PermissionOptionId) acp.RequestPermissionResponse {
	return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(id)}
}

// permissionOptions picks the adapter's single-use allow and its reject option.
// allow_always is never chosen.
func permissionOptions(options []acp.PermissionOption) (allow, reject acp.PermissionOptionId) {
	var rejectAlways acp.PermissionOptionId
	for _, option := range options {
		switch option.Kind {
		case acp.PermissionOptionKindAllowOnce:
			if allow == "" {
				allow = option.OptionId
			}
		case acp.PermissionOptionKindRejectOnce:
			if reject == "" {
				reject = option.OptionId
			}
		case acp.PermissionOptionKindRejectAlways:
			if rejectAlways == "" {
				rejectAlways = option.OptionId
			}
		}
	}
	if reject == "" {
		reject = rejectAlways
	}
	return allow, reject
}

func describePermission(call acp.ToolCallUpdate) PermissionRequest {
	request := PermissionRequest{ToolCallID: string(call.ToolCallId), Title: "Tool call"}
	if call.Title != nil && *call.Title != "" {
		request.Title = *call.Title
	}
	if call.Kind != nil {
		request.Kind = string(*call.Kind)
	}
	for _, location := range call.Locations {
		if location.Path != "" {
			request.Paths = append(request.Paths, location.Path)
		}
	}
	return request
}
