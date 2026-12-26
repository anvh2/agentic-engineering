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
	documentEvent      = "project-documents"
	objectiveEvent     = "project-objectives"
	issueEventInterval = 200 * time.Millisecond
)

type Emitter func(context.Context, string, ...any)

type IssueEvents struct {
	name    string
	emit    Emitter
	mu      sync.Mutex
	changed map[int64]bool
	signal  chan struct{}
}

func StartIssueEvents(ctx context.Context, observers ...Emitter) (*IssueEvents, func()) {
	return startEvents(ctx, issueEvent, observers...)
}

// StartDocumentEvents coalesces document changes like issue changes; the
// event carries the document id.
func StartDocumentEvents(ctx context.Context, observers ...Emitter) (*IssueEvents, func()) {
	return startEvents(ctx, documentEvent, observers...)
}

// StartObjectiveEvents coalesces objective changes the same way.
func StartObjectiveEvents(ctx context.Context, observers ...Emitter) (*IssueEvents, func()) {
	return startEvents(ctx, objectiveEvent, observers...)
}

func startEvents(ctx context.Context, name string, observers ...Emitter) (*IssueEvents, func()) {
	var emit Emitter = runtime.EventsEmit
	if len(observers) > 0 && observers[0] != nil {
		emit = observers[0]
	}
	events := &IssueEvents{name: name, emit: emit, changed: make(map[int64]bool), signal: make(chan struct{}, 1)}
	eventCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go events.emitChanges(eventCtx, done)
	return events, func() {
		cancel()
		<-done
	}
}

func (e *IssueEvents) Notify(issueID int64) {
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
			e.emit(ctx, e.name, id)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(issueEventInterval):
		}
	}
}
