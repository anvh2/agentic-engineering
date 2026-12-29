// Package pathrules decides which file and directory names of a repository
// Antra shows: in the Owner's Workspace browser and in the repository map.
package pathrules

import (
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// NameAllowed reports whether one path element may be shown. It leaves out
// generated dependencies, runtime worktrees, hidden credentials and Git
// internals, and allows common source-control configuration files. This is not
// a secret scanner.
func NameAllowed(name string) bool {
	lower := strings.ToLower(name)
	if strings.ContainsAny(name, "\\:\r\n\t") || !utf8.ValidString(name) {
		return false
	}
	switch lower {
	case "node_modules", "dist", "build", "target", "credentials.json", "secrets.json", "id_rsa", "id_ed25519":
		return false
	case ".github", ".gitignore", ".gitattributes", ".editorconfig", ".golangci.yml", ".golangci.yaml":
		return true
	}
	if strings.HasPrefix(lower, ".") {
		return false
	}
	switch filepath.Ext(lower) {
	case ".pem", ".key", ".p12", ".pfx", ".keystore":
		return false
	}
	return true
}

// PathAllowed reports whether every element of a slash-separated relative path
// may be shown.
func PathAllowed(relative string) bool {
	for _, part := range strings.Split(relative, "/") {
		if !NameAllowed(part) {
			return false
		}
	}
	return true
}
