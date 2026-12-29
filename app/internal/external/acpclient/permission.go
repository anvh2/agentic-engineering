package acpclient

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/coder/acp-go-sdk"
)

// DefaultApprovalTimeout bounds how long a native turn waits for the Owner to
// answer one permission request before the request is cancelled.
const DefaultApprovalTimeout = 10 * time.Minute

// Permission outcomes recorded for a request.
const (
	ApprovalSelected     = "selected"
	ApprovalStopped      = "stopped"
	ApprovalTimedOut     = "timed_out"
	ApprovalDisconnected = "disconnected"
	ApprovalUnattended   = "unattended"
)

var (
	// ErrApprovalNotPending reports a decision for a request that is unknown,
	// already answered, expired, or owned by another conversation.
	ErrApprovalNotPending = errors.New("the approval request is no longer pending")
	// ErrApprovalOption reports a decision naming an option the adapter did
	// not offer for the request.
	ErrApprovalOption = errors.New("the adapter did not offer this option")
	// ErrDecisionAnswer reports an answer that does not fit the form the
	// adapter asked, or is of a different kind than the pending request.
	ErrDecisionAnswer = errors.New("the answer does not fit the question")
)

// PermissionOption is one choice the adapter offered, unchanged.
type PermissionOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// PermissionRequest is a live adapter request waiting for the Owner.
type PermissionRequest struct {
	ID         string             `json:"id"`
	SessionID  string             `json:"session_id"`
	ToolCallID string             `json:"tool_call_id"`
	Title      string             `json:"title"`
	ToolKind   string             `json:"tool_kind,omitempty"`
	Input      string             `json:"input,omitempty"`
	Options    []PermissionOption `json:"options"`
	ExpiresAt  time.Time          `json:"expires_at"`
}

// The kinds of permission option the Owner can choose, for callers outside
// this package that must not import the ACP SDK.
const (
	OptionAllowOnce    = string(acp.PermissionOptionKindAllowOnce)
	OptionAllowAlways  = string(acp.PermissionOptionKindAllowAlways)
	OptionRejectOnce   = string(acp.PermissionOptionKindRejectOnce)
	OptionRejectAlways = string(acp.PermissionOptionKindRejectAlways)
)

// PermissionResolution reports how a request ended.
type PermissionResolution struct {
	ID         string `json:"id"`
	Outcome    string `json:"outcome"`
	OptionID   string `json:"option_id,omitempty"`
	OptionKind string `json:"option_kind,omitempty"`
}

// Rejected reports whether the Owner chose a reject option.
func (r PermissionResolution) Rejected() bool {
	return r.Outcome == ApprovalSelected && (r.OptionKind == string(acp.PermissionOptionKindRejectOnce) || r.OptionKind == string(acp.PermissionOptionKindRejectAlways))
}

// ApprovalSummary describes the permission requests of one turn.
type ApprovalSummary struct {
	Requested int                   `json:"requested"`
	Last      *PermissionResolution `json:"last,omitempty"`
}

// pendingApproval is one adapter request waiting for the Owner, whether it
// asked for a permission or for a form to be filled. check refuses an answer
// the adapter could not accept, so only a valid answer ends the wait.
type pendingApproval struct {
	scope   string
	check   func(answer any) error
	decided chan any
}

// approvals routes Owner decisions to the adapter request that is waiting for
// them. A request is answered at most once and only from its own scope.
type approvals struct {
	mu      sync.Mutex
	pending map[string]*pendingApproval
}

func newApprovalID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (a *approvals) register(id, scope string, check func(any) error) *pendingApproval {
	p := &pendingApproval{scope: scope, check: check, decided: make(chan any, 1)}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pending == nil {
		a.pending = make(map[string]*pendingApproval)
	}
	a.pending[id] = p
	return p
}

func (a *approvals) drop(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.pending, id)
}

// respond delivers one decision. A request from another scope reads as not
// pending, so a conversation cannot probe or answer another one's requests.
func (a *approvals) respond(scope, id string, answer any) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.pending[id]
	if p == nil || p.scope != scope {
		return ErrApprovalNotPending
	}
	if err := p.check(answer); err != nil {
		return err
	}
	delete(a.pending, id)
	p.decided <- answer
	return nil
}

func (a *approvals) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.pending)
}

func permissionOptions(options []acp.PermissionOption) []PermissionOption {
	out := make([]PermissionOption, 0, len(options))
	for _, option := range options {
		out = append(out, PermissionOption{ID: string(option.OptionId), Name: option.Name, Kind: string(option.Kind)})
	}
	return out
}

func permissionTitle(call acp.ToolCallUpdate) (title, kind string) {
	if call.Title != nil {
		title = *call.Title
	}
	if call.Kind != nil {
		kind = string(*call.Kind)
	}
	if title == "" {
		title = "Use a tool"
	}
	return title, kind
}

// CodeAuthRequired is the ACP error code an adapter returns when the native
// harness needs the user to sign in again.
const CodeAuthRequired = -32000

// AdapterError reports the JSON-RPC error an adapter returned for a request,
// so callers outside this package can explain it without the ACP SDK.
func AdapterError(err error) (code int, message string, ok bool) {
	var rpc *acp.RequestError
	if !errors.As(err, &rpc) {
		return 0, "", false
	}
	return rpc.Code, rpc.Message, true
}
