package workflow

import (
	"context"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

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
	return erp.IssueExecutionFailed
}

func PublicError(err error) error {
	if err == nil {
		return nil
	}
	return executionError(err)
}
