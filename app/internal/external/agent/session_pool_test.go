package agent

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeProcess struct {
	id     int
	closed atomic.Bool
}

func (f *fakeProcess) alive() bool         { return !f.closed.Load() }
func (f *fakeProcess) close(time.Duration) { f.closed.Store(true) }
func (f *fakeProcess) isClosed() bool      { return f.closed.Load() }
func newFakePool(log *[]string, mu *sync.Mutex) *sessionPool[*fakeProcess] {
	return &sessionPool[*fakeProcess]{stop: func(id string, s *fakeProcess) {
		s.close(0)
		mu.Lock()
		*log = append(*log, "release:"+id)
		mu.Unlock()
	}}
}

func startFake(counter *atomic.Int32) func(*fakeProcess) (*fakeProcess, error) {
	return func(*fakeProcess) (*fakeProcess, error) {
		return &fakeProcess{id: int(counter.Add(1))}, nil
	}
}

func always(*fakeProcess) bool { return true }

// A timer armed before a turn reacquired the process must not close it: its
// generation is older than the reacquisition.
func TestSessionPoolStaleIdleTimerCannotCloseReacquiredProcess(t *testing.T) {
	var (
		log     []string
		mu      sync.Mutex
		started atomic.Int32
	)
	pool := newFakePool(&log, &mu)
	first, err := pool.acquire("s", always, startFake(&started))
	if err != nil {
		t.Fatal(err)
	}
	pool.idle("s", first, time.Hour)
	pool.mu.Lock()
	staleGen := pool.entries["s"].gen
	pool.mu.Unlock()
	again, err := pool.acquire("s", always, startFake(&started))
	if err != nil || again != first {
		t.Fatalf("idle process not reused: %v", err)
	}
	pool.expire("s", first, staleGen) // the timer callback racing the reacquisition
	if first.isClosed() || pool.live() != 1 {
		t.Fatal("a stale idle timer closed a busy process")
	}
	// Once idle again, a current-generation expiry stops it.
	pool.idle("s", first, time.Hour)
	pool.mu.Lock()
	gen := pool.entries["s"].gen
	pool.mu.Unlock()
	pool.expire("s", first, gen)
	if !first.isClosed() || pool.live() != 0 || !slices.Equal(log, []string{"release:s"}) {
		t.Fatalf("idle expiry: closed=%v live=%d log=%v", first.isClosed(), pool.live(), log)
	}
}

func TestSessionPoolIdleTimerFiresOnlyWhenIdle(t *testing.T) {
	var (
		log     []string
		mu      sync.Mutex
		started atomic.Int32
	)
	pool := newFakePool(&log, &mu)
	s, _ := pool.acquire("s", always, startFake(&started))
	pool.idle("s", s, 10*time.Millisecond)
	deadline := time.Now().Add(5 * time.Second)
	// The pool drops the entry before it closes the process.
	for pool.live() != 0 || !s.isClosed() {
		if time.Now().After(deadline) {
			t.Fatal("idle process was not stopped")
		}
		time.Sleep(time.Millisecond)
	}
}

// Evicting an instance that was already replaced must leave the replacement
// and its credential alone.
func TestSessionPoolEvictionIsScopedToTheInstance(t *testing.T) {
	var (
		log     []string
		mu      sync.Mutex
		started atomic.Int32
	)
	pool := newFakePool(&log, &mu)
	old, _ := pool.acquire("s", always, startFake(&started))
	pool.idle("s", old, time.Hour)
	replacement, _ := pool.acquire("s", func(*fakeProcess) bool { return false }, startFake(&started))
	if replacement == old || !old.isClosed() {
		t.Fatal("changed configuration did not replace the process")
	}
	if pool.evict("s", old) {
		t.Fatal("stale instance eviction reported success")
	}
	if replacement.isClosed() || pool.live() != 1 || len(log) != 1 {
		t.Fatalf("stale eviction touched the replacement: closed=%v log=%v", replacement.isClosed(), log)
	}
	pool.idle("s", old, time.Millisecond) // a stale hand-back arms nothing
	time.Sleep(20 * time.Millisecond)
	if replacement.isClosed() {
		t.Fatal("stale idle hand-back closed the replacement")
	}
}

// Concurrent acquisitions of one session start exactly one process. A request
// that finds it running another turn is refused; the running process is never
// stopped under it.
func TestSessionPoolConcurrentAcquireStartsOneProcess(t *testing.T) {
	var (
		log     []string
		mu      sync.Mutex
		started atomic.Int32
	)
	pool := newFakePool(&log, &mu)
	var (
		wg              sync.WaitGroup
		gate            = make(chan struct{})
		granted, busy   atomic.Int32
		closedWhileHeld atomic.Int32
	)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			s, err := pool.acquire("shared", always, startFake(&started))
			if errors.Is(err, ErrSessionBusy) {
				busy.Add(1)
				return
			}
			if err != nil {
				t.Error(err)
				return
			}
			granted.Add(1)
			time.Sleep(time.Millisecond) // hold it as a running turn would
			if s.isClosed() {
				closedWhileHeld.Add(1)
			}
			pool.idle("shared", s, time.Hour)
		}()
	}
	close(gate)
	wg.Wait()
	if started.Load() != 1 || closedWhileHeld.Load() != 0 || granted.Load()+busy.Load() != 16 || pool.live() != 1 || len(log) != 0 {
		t.Fatalf("started=%d closedWhileHeld=%d granted=%d busy=%d live=%d log=%v",
			started.Load(), closedWhileHeld.Load(), granted.Load(), busy.Load(), pool.live(), log)
	}
}

func TestSessionPoolClosesEverythingOnShutdown(t *testing.T) {
	var (
		log     []string
		mu      sync.Mutex
		started atomic.Int32
	)
	pool := newFakePool(&log, &mu)
	a, _ := pool.acquire("a", always, startFake(&started))
	b, _ := pool.acquire("b", always, startFake(&started))
	pool.idle("a", a, time.Hour)
	pool.closeAll()
	if !a.isClosed() || !b.isClosed() || pool.live() != 0 || len(log) != 2 {
		t.Fatalf("shutdown left processes: %v", log)
	}
	if len(pool.keys) != 0 {
		t.Fatalf("session locks leaked: %d", len(pool.keys))
	}
}

// Reasoning effort is fixed at launch, so a changed effort is a new process.
func TestSessionFingerprintIncludesEffort(t *testing.T) {
	spec := TurnSpec{Binary: Binary{Path: "/bin/claude", Version: "1"}, Workdir: "/w", Model: "m"}
	base := sessionFingerprint(spec)
	spec.Effort = "high"
	if sessionFingerprint(spec) == base {
		t.Fatal("effort change would reuse an incompatible session")
	}
}
