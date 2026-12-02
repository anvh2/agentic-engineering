package cmd

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/telemetry"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
)

// observabilityRuntime owns the analytical connection under the collaboration lease.
type observabilityRuntime struct {
	database *sql.DB
	store    *duckdb.Store
	provider *telemetry.Provider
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
	return &observabilityRuntime{database: database, store: store, provider: telemetry.New(telemetry.Config{})}, nil
}

func (r *observabilityRuntime) close(ctx context.Context) error {
	if r == nil {
		return nil
	}
	return errors.Join(r.provider.Shutdown(ctx), r.database.Close())
}
