package store

import (
	"context"
	"errors"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// Translate maps a store error to the public error a service returns. Public
// errors and cancellation pass through; anything else is logged and hidden
// behind erp.Internal.
func Translate(log logr.Logger, operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrMissing) {
		return erp.NotFound
	}
	if errors.Is(err, ErrStale) {
		return erp.Conflict
	}
	for _, expected := range []error{erp.Unauthenticated, erp.NotFound, erp.Conflict, erp.InvalidArgument,
		erp.Forbidden, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, expected) {
			return err
		}
	}
	log.WithValues("operation", operation).Error(err, "operation failed")
	return erp.Internal
}
