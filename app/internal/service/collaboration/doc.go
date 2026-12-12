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
