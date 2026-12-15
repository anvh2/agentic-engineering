package desktop

import (
	"context"
	"sync"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

type Session struct {
	mu  sync.RWMutex
	ctx context.Context
}

func (d *Session) Set(ctx context.Context) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ctx = ctx
}

func (d *Session) Clear() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ctx = nil
}

func (d *Session) get() (context.Context, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.ctx == nil {
		return nil, erp.NotReady
	}
	return d.ctx, nil
}
