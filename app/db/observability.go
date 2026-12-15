package db

import "embed"

//go:embed migrations/duckdb/*.sql
var ObservabilityMigrations embed.FS
