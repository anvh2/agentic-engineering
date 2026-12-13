package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type Store struct {
	db      *sql.DB
	queries queries
	orm     *gorm.DB
}

type queries interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func NewStore(db *sql.DB) *Store {
	return &Store{db: db, queries: db, orm: bind(db)}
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

func singleUpdate(updated int64, err error) error {
	if err != nil {
		return err
	}
	if updated != 1 {
		return store.ErrStale
	}
	return nil
}

func finishRows(rows *sql.Rows, operation string, cause error) error {
	if err := rows.Close(); err != nil {
		return errors.Join(cause, fmt.Errorf("%s: %w", operation, err))
	}
	return cause
}
