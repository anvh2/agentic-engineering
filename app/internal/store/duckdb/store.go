package duckdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/anvh2/agentic-engineering/app/internal/models/observability"
)

// Store operates on an already opened DuckDB connection. The caller owns the
// driver registration, connection lifecycle, and explicit schema migration.
type Store struct {
	database *sql.DB
}

func New(database *sql.DB) (*Store, error) {
	if database == nil {
		return nil, errors.New("DuckDB database is required")
	}
	return &Store{database: database}, nil
}

// Compatibility aliases keep existing storage callers source-compatible.
type (
	Trace                 = observability.Trace
	Span                  = observability.Span
	Event                 = observability.Event
	Usage                 = observability.Usage
	ContextComponent      = observability.ContextComponent
	ConfigurationSnapshot = observability.ConfigurationSnapshot
	BudgetSnapshot        = observability.BudgetSnapshot
	Batch                 = observability.Batch
)

var ErrConflictingReplay = errors.New("same telemetry UID submitted with different content")

// Ingest writes a bounded batch in one transaction. No external calls or
// publishing occur while the transaction is open. Replayed identical records
// are accepted, but a changed payload under an existing UID is rejected.
func (s *Store) Ingest(ctx context.Context, batch Batch) (err error) {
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
	for _, agent := range batch.Agents {
		if err = insertAgent(ctx, transaction, traceID, agent); err != nil {
			return fmt.Errorf("write agent %s: %w", agent.UID, err)
		}
	}
	for _, turn := range batch.Turns {
		if err = insertTurn(ctx, transaction, traceID, turn); err != nil {
			return fmt.Errorf("write turn %s: %w", turn.UID, err)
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
	for _, access := range batch.Knowledge {
		if err = insertKnowledgeAccess(ctx, transaction, traceID, access); err != nil {
			return fmt.Errorf("write knowledge access %s: %w", access.UID, err)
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
	for _, evidence := range batch.Acceptance {
		if err = insertAcceptance(ctx, transaction, traceID, evidence); err != nil {
			return fmt.Errorf("write acceptance evidence %s: %w", evidence.UID, err)
		}
	}
	for _, artifact := range batch.Delivery {
		if err = insertDelivery(ctx, transaction, traceID, artifact); err != nil {
			return fmt.Errorf("write delivery artifact %s: %w", artifact.UID, err)
		}
	}
	for _, outcome := range batch.SpanOutcomes {
		if err = insertSpanOutcome(ctx, transaction, traceID, outcome); err != nil {
			return fmt.Errorf("write span outcome %s: %w", outcome.UID, err)
		}
	}
	if batch.TraceOutcome != nil {
		if err = insertTraceOutcome(ctx, transaction, traceID, *batch.TraceOutcome); err != nil {
			return fmt.Errorf("write trace outcome %s: %w", batch.TraceOutcome.UID, err)
		}
	}
	if err = transaction.Commit(); err != nil {
		return fmt.Errorf("commit DuckDB ingestion: %w", err)
	}
	return nil
}
