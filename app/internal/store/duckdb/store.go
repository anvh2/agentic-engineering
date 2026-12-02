package duckdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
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

// Trace is one immutable execution-attempt anchor, not the authoritative
// runtime state. The later integration will record live status changes as
// additional events, without using DuckDB to govern acceptance or budget.
type Trace struct {
	UID          string
	TraceID      string
	ProjectUID   string
	IssueUID     string
	ExecutionUID string
	Attempt      int
	Name         string
	Status       string
	StartedAt    time.Time
	EndedAt      *time.Time
}

// Span identifies one observed or explicitly inferred operation.
type Span struct {
	UID        string
	ParentUID  string
	Name       string
	Kind       string
	Status     string
	Source     string
	StartedAt  time.Time
	EndedAt    *time.Time
	DurationMS *int64
	Attributes map[string]string
}

// Event is a diagnostic marker attached to an existing span.
type Event struct {
	UID        string
	SpanUID    string
	Name       string
	OccurredAt time.Time
	Source     string
	Attributes map[string]string
}

// Usage attaches provider-reported or estimated tokens to exactly one model
// span. Nil values represent unknown measurements, not zero consumption.
type Usage struct {
	UID                 string
	SpanUID             string
	Provider            string
	Model               string
	ObservedAt          time.Time
	UncachedInputTokens *int64
	CacheReadTokens     *int64
	CacheCreationTokens *int64
	OutputTokens        *int64
	ReasoningTokens     *int64
	CostMicroUSD        *int64
	CostKind            string
}

// ContextComponent distinguishes availability, selection, injection and
// observed retrieval; counts marked estimated are never native usage records.
type ContextComponent struct {
	UID             string
	SpanUID         string
	ComponentKey    string
	Kind            string
	Action          string
	LoadPolicy      string
	Version         string
	ContentSHA256   string
	ContentBytes    *int64
	EstimatedTokens *int64
	SelectionReason string
	OccurredAt      time.Time
	Source          string
}

type ConfigurationSnapshot struct {
	UID         string
	Fingerprint string
	Metadata    map[string]string
	CapturedAt  time.Time
}

type BudgetSnapshot struct {
	UID                string
	Currency           string
	LimitMicroUSD      *int64
	KnownSpendMicroUSD *int64
	CoverageStatus     string
	RecordedAt         time.Time
}

// Batch is one atomic, replayable set of trace observations. Root spans must
// precede their children. Usage must reference model spans already in the batch
// or committed in an earlier batch.
type Batch struct {
	Trace          Trace
	Spans          []Span
	Events         []Event
	Usage          []Usage
	Context        []ContextComponent
	Configurations []ConfigurationSnapshot
	Budgets        []BudgetSnapshot
}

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
	if err = transaction.Commit(); err != nil {
		return fmt.Errorf("commit DuckDB ingestion: %w", err)
	}
	return nil
}
