package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/telemetry"
	"github.com/anvh2/agentic-engineering/app/internal/service/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
)

// observabilityRuntime owns the analytical connection under the collaboration lease.
type observabilityRuntime struct {
	database io.Closer
	store    *duckdb.Store
	provider *telemetry.Provider
	recorder *tracing.Recorder
}

func startObservability(ctx context.Context, dataDir string) (_ *observabilityRuntime, err error) {
	database, err := duckdb.Open(ctx, filepath.Join(dataDir, "observability.duckdb"))
	if err != nil {
		return nil, fmt.Errorf("open observability store: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, database.Close())
		}
	}()
	if err := duckdb.ApplyMigrations(ctx, database); err != nil {
		return nil, fmt.Errorf("migrate observability store: %w", err)
	}
	store, err := duckdb.New(database)
	if err != nil {
		return nil, fmt.Errorf("initialize observability store: %w", err)
	}
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		return nil, fmt.Errorf("start trace recorder: %w", err)
	}
	return &observabilityRuntime{database: database, store: store, provider: telemetry.New(telemetry.Config{}), recorder: recorder}, nil
}

// tracer returns the execution trace recorder, or nil when observability is
// unavailable. Tracing is best effort and never gates an execution.
func (r *observabilityRuntime) tracer() *tracing.Recorder {
	if r == nil {
		return nil
	}
	return r.recorder
}

func (r *observabilityRuntime) close(ctx context.Context) error {
	if r == nil {
		return nil
	}
	// The recorder drains first so queued spans reach the store before it closes.
	return errors.Join(r.recorder.Close(ctx), r.provider.Shutdown(ctx), r.database.Close())
}
