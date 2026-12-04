// Package db embeds the versioned SQL migrations applied by the SQLite store.
package db

import "embed"

// Migrations holds the forward-only SQL files under migrations/.
//
//go:embed migrations/*.sql
var Migrations embed.FS
