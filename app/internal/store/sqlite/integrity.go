package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// ErrSchemaDrift means the database does not match the migrations it reports
// as applied: a migration changed after it was applied, or the schema lacks
// tables, columns or indexes the migration history creates. Opening it would
// let executions fail later with obscure SQL errors, so it is refused.
var ErrSchemaDrift = errors.New("database schema does not match its migration history")

// repairMigration is the forward repair for databases that applied the first
// version of migration 031 (see the migration's header).
const (
	repairMigration           = "034_repair_issue_conversation_messages.sql"
	issueConversationMessages = 31
)

func checksum(m migration) string {
	sum := sha256.Sum256([]byte(m.sql))
	return hex.EncodeToString(sum[:])
}

// ensureMigrationTable creates the migration ledger, and adds the checksum
// column to a ledger written before checksums were recorded.
func ensureMigrationTable(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL, checksum TEXT)`); err != nil {
		return err
	}
	var present int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('schema_migrations') WHERE name = 'checksum'`).Scan(&present); err != nil {
		return err
	}
	if present == 0 {
		// SHA-256 of the migration text as applied; NULL for migrations applied
		// before checksums were recorded until the schema is verified.
		if _, err := db.ExecContext(ctx, `ALTER TABLE schema_migrations ADD COLUMN checksum TEXT`); err != nil {
			return fmt.Errorf("add migration checksums: %w", err)
		}
	}
	return nil
}

// verifyChecksums refuses a database whose recorded migration text differs
// from the text this build would apply for the same version.
func verifyChecksums(ctx context.Context, db *sql.DB, ms []migration) error {
	rows, err := db.QueryContext(ctx, `SELECT version, name, checksum FROM schema_migrations WHERE checksum IS NOT NULL ORDER BY version`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var changed []string
	for rows.Next() {
		var version int
		var name, recorded string
		if err := rows.Scan(&version, &name, &recorded); err != nil {
			return err
		}
		if version < 1 || version > len(ms) {
			continue // a newer schema is refused separately
		}
		if recorded != checksum(ms[version-1]) {
			changed = append(changed, name)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(changed) > 0 {
		return fmt.Errorf("%w: migrations %s changed after this database applied them; "+
			"the application did not modify the database. Keep a copy of it and report this", ErrSchemaDrift, strings.Join(changed, ", "))
	}
	return nil
}

// recordChecksums stores the checksum of every applied migration that has
// none. It runs only after the schema was verified against the history.
func recordChecksums(ctx context.Context, db *sql.DB, ms []migration) error {
	return withTransaction(ctx, db, func(tx *sql.Tx) error {
		for _, m := range ms {
			if _, err := tx.ExecContext(ctx, `UPDATE schema_migrations SET checksum = ? WHERE version = ? AND checksum IS NULL`, checksum(m), m.version); err != nil {
				return fmt.Errorf("record checksum of %s: %w", m.name, err)
			}
		}
		return nil
	})
}

// schemaShape is what verification compares: each table's columns and the
// names of explicit indexes, triggers and views.
type schemaShape struct {
	columns map[string][]string
	objects []string
}

func readShape(ctx context.Context, db querier) (schemaShape, error) {
	shape := schemaShape{columns: map[string][]string{}}
	rows, err := db.QueryContext(ctx, `SELECT m.name, p.name FROM sqlite_master m JOIN pragma_table_info(m.name) p
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return shape, err
	}
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return shape, errors.Join(err, rows.Close())
		}
		shape.columns[table] = append(shape.columns[table], column)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return shape, err
	}
	rows, err = db.QueryContext(ctx, `SELECT type || ' ' || name FROM sqlite_master
		WHERE type IN ('index', 'trigger', 'view') AND sql IS NOT NULL`)
	if err != nil {
		return shape, err
	}
	for rows.Next() {
		var object string
		if err := rows.Scan(&object); err != nil {
			return shape, errors.Join(err, rows.Close())
		}
		shape.objects = append(shape.objects, object)
	}
	return shape, errors.Join(rows.Err(), rows.Close())
}

// missing lists what the reference has and the database lacks. Extra tables
// and columns are tolerated: they hold data no migration removed.
func (reference schemaShape) missing(actual schemaShape) []string {
	var out []string
	for table, columns := range reference.columns {
		have, ok := actual.columns[table]
		if !ok {
			out = append(out, "table "+table)
			continue
		}
		for _, column := range columns {
			if !slices.Contains(have, column) {
				out = append(out, "column "+table+"."+column)
			}
		}
	}
	for _, object := range reference.objects {
		if !slices.Contains(actual.objects, object) {
			out = append(out, object)
		}
	}
	slices.Sort(out)
	return out
}

// referenceShape is the schema the embedded migrations produce on an empty
// database. It is built once per process, in memory.
var referenceShape = sync.OnceValues(func() (schemaShape, error) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:reference?mode=memory&_pragma=foreign_keys(1)")
	if err != nil {
		return schemaShape{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // an in-memory database lives in one connection
	ms, err := loadMigrations()
	if err != nil {
		return schemaShape{}, err
	}
	if err := ensureMigrationTable(ctx, db); err != nil {
		return schemaShape{}, err
	}
	if err := applyMigrations(ctx, db, ms, nil); err != nil {
		return schemaShape{}, fmt.Errorf("build reference schema: %w", err)
	}
	return readShape(ctx, db)
})

// verifySchema refuses a database that lacks part of the schema its migration
// history creates.
func verifySchema(ctx context.Context, db querier, path string) error {
	reference, err := referenceShape()
	if err != nil {
		return err
	}
	actual, err := readShape(ctx, db)
	if err != nil {
		return fmt.Errorf("read database schema: %w", err)
	}
	if missing := reference.missing(actual); len(missing) > 0 {
		return fmt.Errorf("%w: %s lacks %s. The application did not start, to protect the data. "+
			"Keep a copy of the database and report this; any snapshot taken before an upgrade is kept next to it as %s.v<version>-*.bak",
			ErrSchemaDrift, path, strings.Join(missing, ", "), path)
	}
	return nil
}

// repairIssueConversationMessages applies migration 034. A database that
// applied the first version of 031 receives the current 031, then the first
// version's attribution is carried into messages. The first version's table is
// dropped only when every row was carried; otherwise it is kept.
func repairIssueConversationMessages(ctx context.Context, tx *sql.Tx, ms []migration, carry string) error {
	var hasIssueID int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('messages') WHERE name = 'issue_id'`).Scan(&hasIssueID); err != nil {
		return err
	}
	if hasIssueID == 0 {
		if _, err := tx.ExecContext(ctx, ms[issueConversationMessages-1].sql); err != nil {
			return fmt.Errorf("apply current migration 031: %w", err)
		}
	}
	var legacy int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'issue_conversation_messages'`).Scan(&legacy); err != nil {
		return err
	}
	if legacy == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, carry); err != nil {
		return fmt.Errorf("carry issue conversation attribution: %w", err)
	}
	var uncarried int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM issue_conversation_messages icm
		LEFT JOIN messages m ON m.seq = icm.message_seq
		WHERE m.seq IS NULL OR m.execution_attempt_id IS NULL
		   OR NOT (m.issue_id = icm.issue_id OR EXISTS (
		     SELECT 1 FROM messages owner WHERE owner.issue_id = icm.issue_id
		       AND owner.from_username = 'human' AND owner.idempotency_key = m.idempotency_key))`).Scan(&uncarried)
	if err != nil {
		return err
	}
	if uncarried > 0 {
		return nil // kept: its rows are the only record of that attribution
	}
	_, err = tx.ExecContext(ctx, `DROP TABLE issue_conversation_messages`)
	return err
}
