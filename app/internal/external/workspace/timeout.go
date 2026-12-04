package workspace

import (
	"sync/atomic"
	"time"
)

// DefaultCommandTimeout bounds one Git command run for a workspace.
const DefaultCommandTimeout = 2 * time.Minute

var commandTimeout atomic.Int64

// SetCommandTimeout configures the Git command deadline (GO-15). A
// non-positive value restores the default.
func SetCommandTimeout(d time.Duration) { commandTimeout.Store(int64(d)) }

// CommandTimeout returns the Git command deadline in force.
func CommandTimeout() time.Duration {
	if d := time.Duration(commandTimeout.Load()); d > 0 {
		return d
	}
	return DefaultCommandTimeout
}
