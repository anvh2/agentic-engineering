package desktop

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	issueEvent         = "issue-execution"
	issueEventInterval = 200 * time.Millisecond
)

type Emitter func(context.Context, string, ...any)

type IssueEvents struct {
	emit    Emitter
	mu      sync.Mutex
	changed map[string]bool
	signal  chan struct{}
}

func StartIssueEvents(ctx context.Context, observers ...Emitter) (*IssueEvents, func()) {
	var emit Emitter = runtime.EventsEmit
	if len(observers) > 0 && observers[0] != nil {
		emit = observers[0]
	}
	events := &IssueEvents{emit: emit, changed: make(map[string]bool), signal: make(chan struct{}, 1)}
	eventCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go events.emitChanges(eventCtx, done)
	return events, func() {
		cancel()
		<-done
	}
}

func (e *IssueEvents) Notify(issueID string) {
	e.mu.Lock()
	e.changed[issueID] = true
	e.mu.Unlock()
	select {
	case e.signal <- struct{}{}:
	default:
	}
}

func (e *IssueEvents) emitChanges(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.signal:
		}
		e.mu.Lock()
		ids := slices.Sorted(maps.Keys(e.changed))
		clear(e.changed)
		e.mu.Unlock()
		for _, id := range ids {
			e.emit(ctx, issueEvent, id)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(issueEventInterval):
		}
	}
}
