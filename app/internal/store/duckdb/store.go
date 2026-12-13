package duckdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	observability "github.com/anvh2/agentic-engineering/app/api/observability"
)

type Store struct {
	database *sql.DB
}

func New(database *sql.DB) (*Store, error) {
	if database == nil {
		return nil, errors.New("DuckDB database is required")
	}
	return &Store{database: database}, nil
}

func (s *Store) Ingest(ctx context.Context, batch observability.Batch) (err error) {
	if err := validateBatch(batch); err != nil {
		return err
	}
	transaction, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin DuckDB ingestion: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, transaction.Rollback())
		}
	}()
	traceID, err := insertTrace(ctx, transaction, batch.Trace)
	if err != nil {
		return fmt.Errorf("write trace: %w", err)
	}
	for _, span := range batch.Spans {
		if _, err = insertSpan(ctx, transaction, traceID, span); err != nil {
			return fmt.Errorf("write span %s: %w", span.UID, err)
		}
	}
	for _, event := range batch.Events {
		if err = insertEvent(ctx, transaction, traceID, event); err != nil {
			return fmt.Errorf("write event %s: %w", event.UID, err)
		}
	}
	for _, usage := range batch.Usage {
		if err = insertUsage(ctx, transaction, traceID, usage); err != nil {
			return fmt.Errorf("write usage %s: %w", usage.UID, err)
		}
	}
	for _, component := range batch.Context {
		if err = insertContext(ctx, transaction, traceID, component); err != nil {
			return fmt.Errorf("write context %s: %w", component.UID, err)
		}
	}
	for _, config := range batch.Configurations {
		if err = insertConfiguration(ctx, transaction, traceID, config); err != nil {
			return fmt.Errorf("write configuration %s: %w", config.UID, err)
		}
	}
	for _, budget := range batch.Budgets {
		if err = insertBudget(ctx, transaction, traceID, budget); err != nil {
			return fmt.Errorf("write budget %s: %w", budget.UID, err)
		}
	}
	for _, outcome := range batch.SpanOutcomes {
		if err = applySpanOutcome(ctx, transaction, traceID, outcome); err != nil {
			return fmt.Errorf("write span outcome %s: %w", outcome.SpanUID, err)
		}
	}
	if batch.TraceOutcome != nil {
		if err = applyTraceOutcome(ctx, transaction, traceID, *batch.TraceOutcome); err != nil {
			return fmt.Errorf("write trace outcome: %w", err)
		}
	}
	if err = transaction.Commit(); err != nil {
		return fmt.Errorf("commit DuckDB ingestion: %w", err)
	}
	return nil
}
