package workspace

import (
	"sync/atomic"
	"time"
)

const DefaultCommandTimeout = 2 * time.Minute

var commandTimeout atomic.Int64

func SetCommandTimeout(d time.Duration) { commandTimeout.Store(int64(d)) }

func CommandTimeout() time.Duration {
	if d := time.Duration(commandTimeout.Load()); d > 0 {
		return d
	}
	return DefaultCommandTimeout
}
