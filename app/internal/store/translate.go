package store

import (
	"context"
	"errors"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

func Translate(log logr.Logger, operation string, err error) error {
	return TranslateAs(log, operation, err, erp.Internal)
}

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
