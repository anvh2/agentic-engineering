//go:build !darwin

package agent

import (
	"errors"
	"fmt"
)

// processTable is implemented for macOS, the only platform the application
// ships for. Elsewhere only the harness's own process group can be ended.
func processTable() (map[int][]processIdentity, error) {
	return nil, fmt.Errorf("list processes: %w", errors.ErrUnsupported)
}
