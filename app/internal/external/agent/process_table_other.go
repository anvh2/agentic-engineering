//go:build !darwin

package agent

import (
	"errors"
	"fmt"
)

func processTable() ([]processEntry, error) {
	return nil, fmt.Errorf("list processes: %w", errors.ErrUnsupported)
}
