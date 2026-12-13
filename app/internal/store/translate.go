package store

import (
	"context"
	"errors"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// Translate maps a store error to the public error a service returns. Public
// errors (erp.Code) and cancellation pass through; anything else is logged and hidden
// behind erp.Internal.
func Translate(log logr.Logger, operation string, err error) error {
	return TranslateAs(log, operation, err, erp.Internal)
}

// TranslateAs is Translate with the public error an unexpected failure becomes.
func TranslateAs(log logr.Logger, operation string, err error, unexpected error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrMissing) {
		return erp.NotFound
	}
	if errors.Is(err, ErrStale) {
		return erp.Conflict
	}
	var public erp.Code
	if errors.As(err, &public) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	logger := log.WithValues("operation", operation)
	logger.Error(err, "operation failed")
	return unexpected
}
