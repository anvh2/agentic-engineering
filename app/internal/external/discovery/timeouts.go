package discovery

import (
	"sync/atomic"
	"time"
)

// Deadlines bound the native CLI probes. They are configured once at startup
// (GO-15); the defaults apply until then.
type Deadlines struct {
	// Probe bounds a version or login check of a harness executable.
	Probe time.Duration
	// ModelCatalog bounds the Codex model catalog request.
	ModelCatalog time.Duration
}

// DefaultDeadlines are the values used when nothing is configured.
var DefaultDeadlines = Deadlines{Probe: 5 * time.Second, ModelCatalog: 15 * time.Second}

var configured atomic.Pointer[Deadlines]

// SetTimeouts replaces the probe deadlines. Non-positive values keep the default.
func SetTimeouts(d Deadlines) {
	if d.Probe <= 0 {
		d.Probe = DefaultDeadlines.Probe
	}
	if d.ModelCatalog <= 0 {
		d.ModelCatalog = DefaultDeadlines.ModelCatalog
	}
	configured.Store(&d)
}

// Timeouts returns the deadlines in force.
func Timeouts() Deadlines {
	if d := configured.Load(); d != nil {
		return *d
	}
	return DefaultDeadlines
}
