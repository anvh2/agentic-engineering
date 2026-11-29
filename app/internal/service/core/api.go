// Package core is the V2 domain service. The desktop UI and the embedded MCP
// endpoint both call it directly; neither issues SQL.
//
// Contract for internal/mcp (owned by Codex):
//
//   - Authenticate the bearer token before any MCP protocol handling and pass
//     the returned Principal to every call. Identity and scope never come from
//     tool arguments.
//   - Map errors with errors.Is against the sentinels below. Messages of other
//     errors are internal and must not be returned to agents.
//   - Foreign-scope references return ErrNotFound, never a distinct error, so
//     existence does not leak across objectives.
package core

import "github.com/anvh2/agentic-engineering/app/internal/models/apperr"

// Sentinel errors. Wrapped errors carry a safe, agent-readable detail after the
// sentinel text (for example "conflict: revision is 4").
const (
	ErrUnauthenticated = apperr.Unauthenticated
	ErrNotFound        = apperr.NotFound
	ErrConflict        = apperr.Conflict
	ErrInvalidArgument = apperr.InvalidArgument
	ErrForbidden       = apperr.Forbidden
	ErrInternal        = apperr.Internal
)

// Bounds enforced by core. MCP may pre-check them but core is authoritative.
const (
	MaxMessageBytes        = 16 << 10
	MaxSummaryBytes        = 4 << 10
	MaxIdempotencyKeyBytes = 128
	DefaultReadLimit       = 50
	MaxReadLimit           = 200
)

// SendMessageInput is what an agent may choose. Author, scope and time are
// assigned by core.
type SendMessageInput struct {
	To             string // participant handle in the same objective, or "" for all
	Body           string
	IdempotencyKey string // required; same key + same content returns the original message, different content is ErrConflict
}

// UpdateTaskInput changes a task the caller owns.
type UpdateTaskInput struct {
	TaskID           string
	ExpectedRevision int64
	Status           TaskStatus
	Summary          string
}
