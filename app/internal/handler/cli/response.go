package cli

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// Process exit codes of the antra binary.
const (
	ExitOK           = 0
	ExitFailure      = 1
	ExitUsage        = 2
	ExitUnavailable  = 3
	ExitUnauthorized = 4
	ExitNotFound     = 5
	ExitConflict     = 6
)

// Stable machine-readable error codes in {"error":{"code":...}}.
const (
	CodeUsage        = "usage"
	CodeInvalid      = "invalid_argument"
	CodeNotRunning   = "not_running"
	CodeNotReady     = "not_ready"
	CodeUnauthorized = "unauthorized"
	CodeForbidden    = "forbidden"
	CodeNotFound     = "not_found"
	CodeConflict     = "conflict"
	CodeTimeout      = "timeout"
	CodeCanceled     = "canceled"
	CodeInternal     = "internal"
	// CodeUnavailable is a local tool that cannot answer; it exits with 1.
	CodeUnavailable = "unavailable"
)

// Error is the structured error a command reports.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

type errorEnvelope struct {
	Error *Error `json:"error"`
}

func failure(code, message string) *Error { return &Error{Code: code, Message: message} }

// ExitCode maps an error code to the process exit code.
func ExitCode(code string) int {
	switch code {
	case "":
		return ExitOK
	case CodeUsage, CodeInvalid:
		return ExitUsage
	case CodeNotRunning, CodeNotReady:
		return ExitUnavailable
	case CodeUnauthorized, CodeForbidden:
		return ExitUnauthorized
	case CodeNotFound:
		return ExitNotFound
	case CodeConflict:
		return ExitConflict
	default:
		return ExitFailure
	}
}

var statusOf = map[string]int{
	CodeInvalid:      http.StatusBadRequest,
	CodeNotReady:     http.StatusServiceUnavailable,
	CodeUnauthorized: http.StatusUnauthorized,
	CodeForbidden:    http.StatusForbidden,
	CodeNotFound:     http.StatusNotFound,
	CodeConflict:     http.StatusConflict,
	CodeTimeout:      http.StatusGatewayTimeout,
	CodeInternal:     http.StatusInternalServerError,
}

var (
	notFoundCodes = []erp.Code{erp.NotFound, erp.IssueNotFound}
	conflictCodes = []erp.Code{erp.Conflict, erp.IssueStale, erp.IssueRunning, erp.AgentBusy}
	invalidCodes  = []erp.Code{
		erp.InvalidArgument, erp.IssueInvalid, erp.IssueTitleRequired, erp.IssueTextTooLong, erp.IssueAssignmentRequired,
		erp.CommentLengthInvalid, erp.CommentRequestInvalid, erp.CommentTargetInvalid, erp.CommentNeedsReopen, erp.CommentNotAccepted,
	}
)

// serviceError translates an application service error into a public CLI
// error. Only the service's public message is exposed.
func serviceError(err error) *Error {
	var public *Error
	if errors.As(err, &public) {
		return public
	}
	code := erp.Public(err)
	message := code.Error()
	switch {
	case code == erp.NotReady:
		return failure(CodeNotReady, "the Antra runtime is not ready yet")
	case code == erp.Unauthenticated:
		return failure(CodeUnauthorized, message)
	case code == erp.Forbidden:
		return failure(CodeForbidden, message)
	case oneOf(err, notFoundCodes):
		return failure(CodeNotFound, "not found")
	case oneOf(err, conflictCodes):
		return failure(CodeConflict, message)
	case oneOf(err, invalidCodes):
		return failure(CodeInvalid, message)
	}
	return failure(CodeInternal, message)
}

func oneOf(err error, codes []erp.Code) bool {
	for _, code := range codes {
		if errors.Is(err, code) {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, e *Error) {
	status, ok := statusOf[e.Code]
	if !ok {
		status = http.StatusInternalServerError
	}
	writeJSON(w, status, errorEnvelope{Error: e})
}
