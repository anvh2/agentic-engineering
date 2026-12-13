package discovery

import (
	"sync/atomic"
	"time"
)

type Deadlines struct {
	Probe        time.Duration
	ModelCatalog time.Duration
}

var DefaultDeadlines = Deadlines{Probe: 5 * time.Second, ModelCatalog: 15 * time.Second}

var configured atomic.Pointer[Deadlines]

func SetTimeouts(d Deadlines) {
	if d.Probe <= 0 {
		d.Probe = DefaultDeadlines.Probe
	}
	if d.ModelCatalog <= 0 {
		d.ModelCatalog = DefaultDeadlines.ModelCatalog
	}
	configured.Store(&d)
}

func Timeouts() Deadlines {
	if d := configured.Load(); d != nil {
		return *d
	}
	return DefaultDeadlines
}
