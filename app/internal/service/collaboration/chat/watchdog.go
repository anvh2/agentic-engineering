package chat

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
)

var (
	errSilent  = errors.New("chat turn went silent")
	errClosing = errors.New("Antra is closing")
)

// watchdog stops a chat turn when the agent sends nothing for too long. A
// request waiting for the Owner's answer is not silence: the approval has its
// own timeout, so the watchdog pauses until every open request is settled.
type watchdog struct {
	mu      sync.Mutex
	silence time.Duration
	cancel  func(error)
	timer   *time.Timer
	open    int
	done    bool
}

type watchdogKey struct{}

// startWatchdog arms the watchdog. A zero silence turns it off.
func startWatchdog(silence time.Duration, cancel func(error)) *watchdog {
	w := &watchdog{silence: silence, cancel: cancel}
	if silence > 0 {
		w.timer = time.AfterFunc(silence, w.expire)
	}
	return w
}

func watchdogFrom(ctx context.Context) *watchdog {
	w, _ := ctx.Value(watchdogKey{}).(*watchdog)
	return w
}

func (w *watchdog) expire() {
	w.mu.Lock()
	fire := !w.done && w.open == 0
	w.mu.Unlock()
	if fire {
		w.cancel(errSilent)
	}
}

// observe records one update from the agent. Any update counts as activity;
// a permission or decision request pauses the watchdog until it is settled.
func (w *watchdog) observe(update acpclient.Update) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done {
		return
	}
	switch {
	case update.Permission != nil || update.Decision != nil:
		w.open++
	case (update.PermissionResolved != nil || update.DecisionResolved != nil) && w.open > 0:
		w.open--
	}
	w.rearm()
}

// touch records activity that does not come as an update, such as the
// session starting.
func (w *watchdog) touch() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.done {
		w.rearm()
	}
}

func (w *watchdog) rearm() {
	if w.timer == nil {
		return
	}
	w.timer.Stop()
	if w.open == 0 {
		w.timer.Reset(w.silence)
	}
}

// waiting reports whether a request was waiting for the Owner's answer.
func (w *watchdog) waiting() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.open > 0
}

func (w *watchdog) stop() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.done = true
	if w.timer != nil {
		w.timer.Stop()
	}
}
