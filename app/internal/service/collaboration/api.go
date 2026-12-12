// Package collaboration is the mailbox of an execution. The desktop UI and the
// embedded MCP endpoint both call it directly; neither issues SQL.
//
// Contract for internal/handler/mcp:
//
//   - Authenticate the bearer token (execution/runtime) before any MCP protocol
//     handling and pass the returned Principal to every call. Identity and
//     scope never come from tool arguments.
//   - Map errors with errors.Is against the sentinels in internal/pkg/erp.
//     Messages of other errors are internal and must not be returned to agents.
//   - Foreign-scope references return erp.NotFound, never a distinct error, so
//     existence does not leak across objectives.
package collaboration

// Bounds enforced by collaboration. MCP may pre-check them but collaboration is authoritative.
const (
	MaxMessageBytes        = 16 << 10
	MaxSummaryBytes        = 4 << 10
	MaxIdempotencyKeyBytes = 128
	DefaultReadLimit       = 50
	MaxReadLimit           = 200
	MaxReadPageBytes       = 64 << 10
)

// SendMessageInput is what an agent may choose. Author, scope and time are
// assigned by collaboration.
type SendMessageInput struct {
	To             string // participant handle in the same objective, or "" for all
	Body           string
	IdempotencyKey string // required; same key + same content returns the original message, different content is ErrConflict
}
