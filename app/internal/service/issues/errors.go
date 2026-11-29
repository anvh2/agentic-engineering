package issues

import (
	"context"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/models/apperr"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

// ErrExecutionFailed is the user-facing error for a failed internal operation.
const ErrExecutionFailed = apperr.IssueExecutionFailed

func executionError(err error) error {
	for _, expected := range []error{
		ErrInvalidRequest, ErrNotFound, ErrAlreadyRunning, ErrAwaitingDirector,
		ErrNotInReview, ErrStale, core.ErrConflict, context.Canceled, context.DeadlineExceeded,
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
