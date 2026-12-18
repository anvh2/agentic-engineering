package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const removedTable = "upgrade_removed"

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type upgradeReport struct {
	FromVersion int                `json:"fromVersion"`
	ToVersion   int                `json:"toVersion"`
	UpgradedAt  string             `json:"upgradedAt"`
	Backup      string             `json:"backup"`
	Removed     map[string]float64 `json:"removed"`
}

func upgradeDatabase(ctx context.Context, db *sql.DB, path string, ms []migration, current int) error {
	var backup string
	if current > 0 {
		if err := checkIntegrity(ctx, db); err != nil {
			return fmt.Errorf("the database was not upgraded: %w", err)
		}
		if err := checkForeignKeys(ctx, db); err != nil {
			return fmt.Errorf("the database was not upgraded: %w", err)
		}
		var err error
		if backup, err = backupSchema(ctx, db, path, current); err != nil {
			return err
		}
		if err := verifyBackup(ctx, db, backup); err != nil {
			return fmt.Errorf("the database was not upgraded: backup %s: %w", backup, err)
		}
	}
	var reportPath string
	err := applyMigrations(ctx, db, ms, func(tx *sql.Tx, removed map[string]float64) error {
		if err := verifySchema(ctx, tx, path); err != nil {
			return err
		}
		if backup == "" || len(removed) == 0 {
			return nil
		}
		reportPath = strings.TrimSuffix(backup, ".bak") + ".report.json"
		report := upgradeReport{
			FromVersion: current,
			ToVersion:   len(ms),
			UpgradedAt:  utcNow(),
			Backup:      backup,
			Removed:     removed,
		}
		return writeUpgradeReport(reportPath, report)
	})
	if err == nil || backup == "" {
		return err
	}
	// An error can follow the commit (the deferred pragma or closing the
	// connection). Only a database still at its old version is unchanged;
	// otherwise keep the backup and the report, and say so.
	var after int
	if readErr := db.QueryRowContext(context.WithoutCancel(ctx), `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&after); readErr != nil || after != current {
		return fmt.Errorf("the upgrade from version %d reported an error and may have changed the database; the backup is kept at %s: %w", current, backup, errors.Join(err, readErr))
	}
	if reportPath != "" {
		if removeErr := os.Remove(reportPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}
	// The database is unchanged, so the backup is a redundant copy: keeping it
	// would add one full-size file per refused launch.
	if removeErr := os.Remove(backup); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		err = errors.Join(err, removeErr)
	}
	return fmt.Errorf("the upgrade failed and the database is unchanged at version %d: %w", current, err)
}

// legacyResetVersion is the migration (057_target_models) that discards every
// row written before it. A database older than it holds only legacy data the
// Owner accepted to reset before release.
const legacyResetVersion = 57

type legacyUpgradeError struct {
	from  int
	cause error
}

func (e *legacyUpgradeError) Error() string {
	return fmt.Sprintf("the legacy database at version %d could not be upgraded: %v", e.from, e.cause)
}

func (e *legacyUpgradeError) Unwrap() error { return e.cause }

type legacyReport struct {
	FromVersion int    `json:"fromVersion"`
	SetAsideAt  string `json:"setAsideAt"`
	LegacyFile  string `json:"legacyFile"`
	Reason      string `json:"reason"`
	// NotifiedAt is when the Owner was told; empty until then.
	NotifiedAt string `json:"notifiedAt,omitempty"`
}

// SetAside is a legacy database that could not be upgraded and was moved
// beside the store, as its report describes it.
type SetAside struct {
	File        string
	FromVersion int
	SetAsideAt  string
	Notified    bool
	report      string
}

// SetAsideDatabases lists the legacy databases set aside beside the store at
// path, oldest first.
func SetAsideDatabases(path string) ([]SetAside, error) {
	reports, err := filepath.Glob(path + ".legacy-v*.report.json")
	if err != nil {
		return nil, err
	}
	var found []SetAside
	for _, name := range reports {
		raw, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		var report legacyReport
		if err := json.Unmarshal(raw, &report); err != nil {
			return nil, fmt.Errorf("read %s: %w", filepath.Base(name), err)
		}
		found = append(found, SetAside{
			File:        strings.TrimSuffix(name, ".report.json"),
			FromVersion: report.FromVersion,
			SetAsideAt:  report.SetAsideAt,
			Notified:    report.NotifiedAt != "",
			report:      name,
		})
	}
	return found, nil
}

// MarkNotified records in the report that the Owner was told about it.
func MarkNotified(aside SetAside) error {
	raw, err := os.ReadFile(aside.report)
	if err != nil {
		return err
	}
	var report legacyReport
	if err := json.Unmarshal(raw, &report); err != nil {
		return err
	}
	report.NotifiedAt = utcNow()
	return writeLegacyReport(aside.report, report)
}

// setLegacyAside moves a legacy database that cannot be upgraded, with its WAL
// files, to a new name beside it and writes a report naming it, so the next
// open starts with the target schema. Nothing is deleted.
func setLegacyAside(path string, legacy *legacyUpgradeError) error {
	stamp := time.Now().UTC().Format("20060102T150405Z")
	aside := fmt.Sprintf("%s.legacy-v%d-%s", path, legacy.from, stamp)
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Rename(path+suffix, aside+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.Join(legacy, fmt.Errorf("set the legacy database aside: %w", err))
		}
	}
	if err := os.Rename(path, aside); err != nil {
		return errors.Join(legacy, fmt.Errorf("set the legacy database aside: %w", err))
	}
	return writeLegacyReport(aside+".report.json", legacyReport{
		FromVersion: legacy.from,
		SetAsideAt:  utcNow(),
		LegacyFile:  aside,
		Reason:      legacy.cause.Error(),
	})
}

func writeLegacyReport(path string, report legacyReport) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write legacy report: %w", err)
	}
	return nil
}

func applyMigrations(ctx context.Context, db *sql.DB, ms []migration, accept func(*sql.Tx, map[string]float64) error) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	defer func() {
		if _, restoreErr := conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys = ON"); restoreErr != nil {
			err = errors.Join(err, fmt.Errorf("restore foreign keys: %w", restoreErr))
		}
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin SQLite transaction: %w", err)
	}
	defer func() { err = rollbackOnReturn(tx, err) }()
	var current int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return err
	}
	if current >= len(ms) {
		return nil
	}
	for _, m := range ms[current:] {
		if err := applyMigration(ctx, tx, ms, m); err != nil {
			return fmt.Errorf("apply %s: %w", m.name, err)
		}
	}
	if err := checkForeignKeys(ctx, tx); err != nil {
		return err
	}
	removed, err := takeRemoved(ctx, tx)
	if err != nil {
		return err
	}
	if accept != nil {
		if err := accept(tx, removed); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func applyMigration(ctx context.Context, tx *sql.Tx, ms []migration, m migration) error {
	switch {
	case m.legacyImport:
		legacy, err := hasLegacyDesktopRecords(ctx, tx)
		if err != nil {
			return err
		}
		if legacy {
			if _, err := tx.ExecContext(ctx, ms[3].sql); err != nil {
				return fmt.Errorf("create normalized desktop schema for legacy import: %w", err)
			}
			if _, err := tx.ExecContext(ctx, m.sql); err != nil {
				return err
			}
		}
	case m.repair:
		if err := repairIssueConversationMessages(ctx, tx, ms, m.sql); err != nil {
			return err
		}
	default:
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, name, applied_at, checksum) VALUES (?, ?, ?, ?)`,
		m.version, m.name, time.Now().UTC().Format(time.RFC3339Nano), checksum(m))
	return err
}

func takeRemoved(ctx context.Context, tx *sql.Tx) (map[string]float64, error) {
	var counted int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM temp.sqlite_master WHERE name = ?`, removedTable).Scan(&counted); err != nil {
		return nil, err
	}
	if counted == 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT item, amount FROM temp.`+removedTable)
	if err != nil {
		return nil, err
	}
	removed := map[string]float64{}
	for rows.Next() {
		var item string
		var amount float64
		if err := rows.Scan(&item, &amount); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		removed[item] = amount
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `DROP TABLE temp.`+removedTable)
	return removed, err
}

func writeUpgradeReport(path string, report upgradeReport) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write upgrade report: %w", err)
	}
	return nil
}

func backupSchema(ctx context.Context, db *sql.DB, path string, version int) (backup string, err error) {
	target, err := os.CreateTemp(filepath.Dir(path), fmt.Sprintf("%s.v%d-*.bak", filepath.Base(path), version))
	if err != nil {
		return "", fmt.Errorf("reserve schema backup: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(target.Name()))
		}
	}()
	if err := target.Close(); err != nil {
		return "", fmt.Errorf("close empty schema backup: %w", err)
	}
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", target.Name()); err != nil {
		return "", fmt.Errorf("snapshot before migration: %w", err)
	}
	return target.Name(), nil
}

func verifyBackup(ctx context.Context, db *sql.DB, backup string) (err error) {
	dsn := url.URL{Scheme: "file", Path: backup, RawQuery: "mode=ro"}
	snapshot, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, snapshot.Close()) }()
	if err := checkIntegrity(ctx, snapshot); err != nil {
		return err
	}
	want, err := tableSizes(ctx, db)
	if err != nil {
		return err
	}
	got, err := tableSizes(ctx, snapshot)
	if err != nil {
		return err
	}
	if !maps.Equal(want, got) {
		return fmt.Errorf("the snapshot has other rows than the database: %v, want %v", got, want)
	}
	return nil
}

func tableSizes(ctx context.Context, db *sql.DB) (map[string]int, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return nil, err
	}
	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		tables = append(tables, table)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	counts := make(map[string]int, len(tables))
	for _, table := range tables {
		var n int
		quoted := `"` + strings.ReplaceAll(table, `"`, `""`) + `"`
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+quoted).Scan(&n); err != nil {
			return nil, fmt.Errorf("count %s: %w", table, err)
		}
		counts[table] = n
	}
	return counts, nil
}

func checkIntegrity(ctx context.Context, db *sql.DB) error {
	var result string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&result); err != nil {
		return fmt.Errorf("integrity check: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("integrity check failed: %s", result)
	}
	return nil
}

func checkForeignKeys(ctx context.Context, q querier) error {
	rows, err := q.QueryContext(ctx, `SELECT "table", "parent", COUNT(*) FROM pragma_foreign_key_check GROUP BY "table", "parent" ORDER BY 1, 2`)
	if err != nil {
		return fmt.Errorf("foreign key check: %w", err)
	}
	var broken []string
	for rows.Next() {
		var table, parent string
		var n int
		if err := rows.Scan(&table, &parent, &n); err != nil {
			return errors.Join(err, rows.Close())
		}
		broken = append(broken, fmt.Sprintf("%d in %s referencing a missing row of %s", n, table, parent))
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if len(broken) > 0 {
		return fmt.Errorf("foreign key violations: %s", strings.Join(broken, "; "))
	}
	return nil
}
