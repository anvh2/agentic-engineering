package agent

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrSessionBusy means a turn asked for a persistent session whose process is
// still running another turn. The runtime runs one turn per session at a time,
// so this is a contract violation: neither process is touched, and no per-turn
// fallback runs, because that would use the same native session concurrently.
var ErrSessionBusy = errors.New("persistent session is running another turn")

// pooledSession is a live native process kept between turns.
type pooledSession interface {
	comparable
	alive() bool
	close(grace time.Duration)
}

// sessionPool owns the persistent processes of one harness, keyed by runtime
// session ID. It is the single place that decides when a process is reused,
// replaced, idled out or evicted, so the Claude and Codex transports cannot
// drift apart on lifecycle rules:
//
//   - Acquisition and eviction of one session ID are serialized, so a session
//     never has two processes and a credential is never released after its
//     replacement was issued.
//   - A process handed to a turn is busy until the turn hands it back. The idle
//     timer is armed only then, and carries a generation: a timer that fires
//     after the process was reacquired finds a newer generation and does nothing.
//   - Eviction names the instance. A stale caller cannot close the process
//     that replaced the one it held.
type sessionPool[S pooledSession] struct {
	// stop ends a process and revokes the credential it was launched with.
	stop func(id string, s S)

	mu      sync.Mutex
	entries map[string]*poolEntry[S]
	keys    map[string]*keyLock
}

type poolEntry[S pooledSession] struct {
	session S
	busy    bool
	gen     uint64
	timer   *time.Timer
}

type keyLock struct {
	sync.Mutex
	refs int
}

// lock serializes lifecycle changes of one session ID and returns its unlock.
// Locks are reference counted so the map never outgrows the sessions in use.
func (p *sessionPool[S]) lock(id string) func() {
	p.mu.Lock()
	if p.keys == nil {
		p.keys = map[string]*keyLock{}
	}
	k := p.keys[id]
	if k == nil {
		k = &keyLock{}
		p.keys[id] = k
	}
	k.refs++
	p.mu.Unlock()
	k.Lock()
	return func() {
		k.Unlock()
		p.mu.Lock()
		if k.refs--; k.refs == 0 {
			delete(p.keys, id)
		}
		p.mu.Unlock()
	}
}

// acquire returns a busy process for id. A live process is reused when
// reusable accepts it; otherwise the current one is stopped first and start
// launches a replacement, given the process it replaces (zero when none).
func (p *sessionPool[S]) acquire(id string, reusable func(S) bool, start func(previous S) (S, error)) (S, error) {
	unlock := p.lock(id)
	defer unlock()
	var zero S
	p.mu.Lock()
	e := p.entries[id]
	if e != nil && e.busy {
		p.mu.Unlock()
		return zero, ErrSessionBusy
	}
	if e != nil && e.session.alive() && reusable(e.session) {
		e.busy = true
		e.gen++
		stopTimer(e)
		p.mu.Unlock()
		return e.session, nil
	}
	previous := zero
	if e != nil {
		previous = e.session
		delete(p.entries, id)
		e.gen++
		stopTimer(e)
	}
	p.mu.Unlock()
	if previous != zero {
		p.stop(id, previous)
	}
	s, err := start(previous)
	if err != nil {
		return zero, err
	}
	p.mu.Lock()
	if p.entries == nil {
		p.entries = map[string]*poolEntry[S]{}
	}
	p.entries[id] = &poolEntry[S]{session: s, busy: true}
	p.mu.Unlock()
	return s, nil
}

// idle hands a healthy process back after its turn and arms its idle timer.
// It does nothing when s is no longer the session's current process.
func (p *sessionPool[S]) idle(id string, s S, after time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.entries[id]
	if e == nil || e.session != s {
		return
	}
	e.busy = false
	e.gen++
	stopTimer(e)
	gen := e.gen
	e.timer = time.AfterFunc(after, func() { p.expire(id, s, gen) })
}

// expire stops a process that stayed idle for a whole period. A process that
// was reacquired, replaced or evicted since the timer was armed is left alone.
func (p *sessionPool[S]) expire(id string, s S, gen uint64) {
	unlock := p.lock(id)
	defer unlock()
	p.mu.Lock()
	e := p.entries[id]
	if e == nil || e.session != s || e.busy || e.gen != gen {
		p.mu.Unlock()
		return
	}
	delete(p.entries, id)
	p.mu.Unlock()
	p.stop(id, s)
}

// evict stops s when it is still the session's current process. It reports
// whether it stopped anything.
func (p *sessionPool[S]) evict(id string, s S) bool {
	unlock := p.lock(id)
	defer unlock()
	p.mu.Lock()
	e := p.entries[id]
	if e == nil || e.session != s {
		p.mu.Unlock()
		return false
	}
	delete(p.entries, id)
	e.gen++
	stopTimer(e)
	p.mu.Unlock()
	p.stop(id, s)
	return true
}

// evictID stops whatever process the session currently has.
func (p *sessionPool[S]) evictID(id string) bool {
	p.mu.Lock()
	e := p.entries[id]
	p.mu.Unlock()
	if e == nil {
		return false
	}
	return p.evict(id, e.session)
}

// closeAll stops every process; the runner calls it on shutdown.
func (p *sessionPool[S]) closeAll() {
	p.mu.Lock()
	ids := make([]string, 0, len(p.entries))
	for id := range p.entries {
		ids = append(ids, id)
	}
	p.mu.Unlock()
	for _, id := range ids {
		p.evictID(id)
	}
}

// live reports how many processes are kept.
func (p *sessionPool[S]) live() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.entries)
}

func stopTimer[S pooledSession](e *poolEntry[S]) {
	if e.timer != nil {
		e.timer.Stop()
		e.timer = nil
	}
}

// sessionFingerprint names everything a process is launched with that a later
// turn cannot change in place. A difference starts a new process.
func sessionFingerprint(spec TurnSpec) string {
	return strings.Join([]string{spec.Binary.Path, spec.Binary.Version, spec.Workdir, spec.Model, spec.Effort,
		string(spec.Access), strings.Join(spec.AddDirs, "\x00"), strconv.FormatBool(spec.Lean), spec.MCPURL}, "\x1f")
}

// current returns the session's process, busy or not.
func (p *sessionPool[S]) current(id string) (S, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.entries[id]
	if e == nil {
		var zero S
		return zero, false
	}
	return e.session, true
}
