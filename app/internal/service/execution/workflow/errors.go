package workflow

import (
	"context"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// ErrExecutionFailed is the user-facing error for a failed internal operation.
const ErrExecutionFailed = erp.IssueExecutionFailed

// executionError reduces err to its public catalog code. The most specific code
// wraps the others, so it is the first one found in the chain.
func executionError(err error) error {
	var code erp.Code
	if errors.As(err, &code) {
		return code
	}
	for _, expected := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, expected) {
			return expected
		}
	}
	return ErrExecutionFailed
}

// PublicError maps application errors to the desktop error contract.
func PublicError(err error) error {
	if err == nil {
		return nil
	}
	return executionError(err)
}
