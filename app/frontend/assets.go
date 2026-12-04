// Package frontend exposes the desktop application's embedded web assets.
package frontend

import "embed"

//go:embed all:dist
var assets embed.FS

func Assets() embed.FS {
	return assets
}
