package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// Store is the SQLite implementation of every persistence contract of the
// application: one type, so that a transaction can span modules.
// A transaction binds the same operations to its connection.
type Store struct {
	db      *sql.DB
	queries queries
	// orm builds statements on the same connection or transaction as queries.
	orm *gorm.DB
}

var _ store.TxStore = (*Store)(nil)

type queries interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func NewStore(db *sql.DB) *Store {
	return &Store{db: db, queries: db, orm: bind(db)}
}

// Transaction takes SQLite's immediate write lock and releases it even if
// the callback panics or the caller cancels during the transaction.
func (s *Store) Transaction(ctx context.Context, work func(store.Tx) error) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		return work(&Store{queries: tx, orm: bind(tx)})
	})
}

func withTransaction(ctx context.Context, db *sql.DB, work func(*sql.Tx) error) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin SQLite transaction: %w", err)
	}
	defer func() { err = rollbackOnReturn(tx, err) }()
	if err := work(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func rollbackOnReturn(tx *sql.Tx, cause error) error {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		return errors.Join(cause, fmt.Errorf("roll back SQLite transaction: %w", err))
	}
	return cause
}

func missing(err error) error {
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, gorm.ErrRecordNotFound) {
		return store.ErrMissing
	}
	return err
}

// singleUpdate is singleWrite for a query set update.
func singleUpdate(updated int64, err error) error {
	if err != nil {
		return err
	}
	if updated != 1 {
		return store.ErrStale
	}
	return nil
}

func singleWrite(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read affected row count: %w", err)
	}
	if count != 1 {
		return store.ErrStale
	}
	return nil
}

func parseTS(v string) (time.Time, error) {
	stamp, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse stored timestamp: %w", err)
	}
	return stamp, nil
}

type timeScanner struct{ t *time.Time }

func (ts timeScanner) Scan(v any) error {
	var value string
	switch input := v.(type) {
	case string:
		value = input
	case []byte:
		value = string(input)
	case nil:
		*ts.t = time.Time{}
		return nil
	default:
		return fmt.Errorf("unsupported time value %T", v)
	}
	parsed, err := parseTS(value)
	if err != nil {
		return err
	}
	*ts.t = parsed
	return nil
}

func scanTime(t *time.Time) timeScanner { return timeScanner{t: t} }

func finishRows(rows *sql.Rows, operation string, cause error) error {
	if err := rows.Close(); err != nil {
		return errors.Join(cause, fmt.Errorf("%s: %w", operation, err))
	}
	return cause
}
