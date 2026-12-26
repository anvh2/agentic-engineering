package discovery

import (
	"fmt"
	"os"
)

// Locate returns the first executable named name on the CLI search paths used
// by Scan. Unlike Scan it runs nothing, so callers can resolve a native CLI
// for a read-only listing without probing its version or login state.
func Locate(name string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory to locate %s: %w", name, err)
	}
	paths, err := candidates(name, home)
	if err != nil {
		return "", err
	}
	for _, path := range paths {
		if executable(path) {
			return path, nil
		}
	}
	return "", fmt.Errorf("%s executable not found", name)
}
