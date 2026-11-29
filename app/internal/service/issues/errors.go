package issues

import (
	"context"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// ErrExecutionFailed is the user-facing error for a failed internal operation.
const ErrExecutionFailed = erp.IssueExecutionFailed

func executionError(err error) error {
	for _, expected := range []error{
		ErrInvalidRequest, ErrNotFound, ErrAlreadyRunning, ErrAwaitingDirector,
		ErrNotInReview, ErrStale, erp.Conflict, context.Canceled, context.DeadlineExceeded,
	} {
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
