package workflow

import (
	"context"
	"time"
)

// startHeartbeat checkpoints a running turn periodically when it made progress,
// so a crash loses at most one interval of it. The returned function stops the heartbeat and
// waits for it.
func (s *Service) startHeartbeat(ctx context.Context, e *execution) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(s.heartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.mu.Lock()
				// A failed checkpoint records itself and cancels the worker.
				err := s.persistChangedLocked(e)
				s.mu.Unlock()
				if err != nil {
					return
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
