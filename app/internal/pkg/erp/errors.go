// Package erp (error repository) defines the public errors shared by desktop and MCP handlers.
package erp

import (
	"errors"
)

type Code uint16

const (
	Internal Code = iota + 1
	NotReady
	Unauthenticated
	NotFound
	Conflict
	InvalidArgument
	Forbidden
	WakeBudgetExhausted
	IssueInvalid
	IssueNotFound
	IssueRunning
	IssueAwaitingDirector
	IssueNotInReview
	IssueStale
	IssueExecutionFailed
	KnowledgeFailed
	TerminalFailed
	end
)

var messages = [end]string{
	Internal:              "internal error",
	NotReady:              "desktop is not ready",
	Unauthenticated:       "unauthenticated",
	NotFound:              "not found",
	Conflict:              "conflict",
	InvalidArgument:       "invalid argument",
	Forbidden:             "forbidden",
	WakeBudgetExhausted:   "wake budget exhausted",
	IssueInvalid:          "invalid issue execution request",
	IssueNotFound:         "issue has no execution",
	IssueRunning:          "issue is already being executed",
	IssueAwaitingDirector: "issue is in review and waits for the Director",
	IssueNotInReview:      "only an independently reviewed issue can be accepted",
	IssueStale:            "implementation changed after review approval",
	IssueExecutionFailed:  "issue execution failed; see application diagnostics",
	KnowledgeFailed:       "unable to complete the requested knowledge operation",
	TerminalFailed:        "unable to open the native harness in Terminal",
}

func (code Code) Error() string {
	if code == 0 || code >= end {
		return messages[Internal]
	}
	return messages[code]
}

// Public exposes only catalog messages even when an error carries a private cause.
func Public(err error) Code {
	var code Code
	if errors.As(err, &code) {
		return code
	}
	return Internal
}
