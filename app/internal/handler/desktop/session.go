package desktop

import (
	"context"
	"sync"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// Session is the desktop's application context. Until it is set, calls report
// that the desktop is not ready; after Fail they report why it never will be.
type Session struct {
	mu     sync.RWMutex
	ctx    context.Context
	failed error
}

func (d *Session) Set(ctx context.Context) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ctx = ctx
	d.failed = nil
}

// Fail records that startup failed so calls stop reporting "not ready".
func (d *Session) Fail(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ctx = nil
	d.failed = err
}

func (d *Session) Clear() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ctx = nil
	d.failed = nil
}

func (d *Session) get() (context.Context, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.ctx == nil {
		if d.failed != nil {
			return nil, d.failed
		}
		return nil, erp.NotReady
	}
	return d.ctx, nil
}
