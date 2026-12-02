// Package db embeds versioned migrations for the application's databases.
package db

import "embed"

// ObservabilityMigrations is independent from the SQLite business migrations.
// Explicit DuckDB migration is required; opening the desktop does not apply it.
//
//go:embed migrations/duckdb/*.sql
var ObservabilityMigrations embed.FS
