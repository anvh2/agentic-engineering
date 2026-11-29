package desktop

import (
	"context"
	"sync"

	"github.com/anvh2/agentic-engineering/app/internal/models/apperr"
)

// Session supplies the lifecycle context to Wails methods that take no context.
type Session struct {
	mu  sync.RWMutex
	ctx context.Context
}

func (d *Session) Set(ctx context.Context) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ctx = ctx
}

// Clear closes the desktop request boundary during shutdown.
func (d *Session) Clear() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ctx = nil
}

func (d *Session) get() (context.Context, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.ctx == nil {
		return nil, apperr.NotReady
	}
	return d.ctx, nil
}
