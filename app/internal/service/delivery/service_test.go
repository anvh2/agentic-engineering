package delivery

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/delivery"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// flakyStore fails the first few Delivery reads, the way a busy database
// would, then reports a planned delivery so Drive returns cleanly.
type flakyStore struct {
	Store

	mu    sync.Mutex
	fails int
	calls int
}

func (f *flakyStore) Delivery(_ context.Context, id int64) (api.Delivery, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.calls <= f.fails {
		return api.Delivery{}, errors.New("database is locked")
	}
	var d api.Delivery
	d.ID = id
	d.Status = models.DeliveryStatusPlanned
	return d, nil
}

func (f *flakyStore) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type nopGit struct{ Git }
type nopProvider struct{ Provider }

func newTestService(t *testing.T, store Store) *service {
	t.Helper()
	svc, err := New(context.Background(), Config{
		Store:    store,
		Git:      nopGit{},
		Provider: nopProvider{},
		PatchDir: t.TempDir(),
		Log:      logr.Discard(),
	})
	if err != nil {
		t.Fatal(err)
	}
	s := svc.(*service)
	t.Cleanup(func() { _ = s.Close(context.Background()) })
	return s
}

func TestDriveErrorIsDrivenAgain(t *testing.T) {
	store := &flakyStore{fails: 2}
	s := newTestService(t, store)
	var delays []int
	var mu sync.Mutex
	s.redriveDelay = func(failures int) time.Duration {
		mu.Lock()
		delays = append(delays, failures)
		mu.Unlock()
		return time.Millisecond
	}

	s.kick(7)

	deadline := time.Now().Add(5 * time.Second)
	for store.count() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("delivery was driven %d times, want 3", store.count())
		}
		time.Sleep(time.Millisecond)
	}
	waitIdle(t, s, 7)

	mu.Lock()
	defer mu.Unlock()
	if len(delays) != 2 || delays[0] != 1 || delays[1] != 2 {
		t.Fatalf("redrive delays asked for failures %v, want [1 2]", delays)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := s.failures[7]; n != 0 {
		t.Fatalf("failure count after success = %d, want 0", n)
	}
}

func TestClosedServiceDoesNotDriveAgain(t *testing.T) {
	store := &flakyStore{fails: 100}
	s := newTestService(t, store)
	s.redriveDelay = func(int) time.Duration { return 20 * time.Millisecond }

	s.kick(7)
	waitIdle(t, s, 7)
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := store.count()
	time.Sleep(100 * time.Millisecond)
	if got := store.count(); got != calls {
		t.Fatalf("delivery was driven %d more times after Close", got-calls)
	}
}

func TestBackoffIsBounded(t *testing.T) {
	if got := backoff(1); got != firstRedrive {
		t.Fatalf("backoff(1) = %s, want %s", got, firstRedrive)
	}
	if got := backoff(2); got != 2*firstRedrive {
		t.Fatalf("backoff(2) = %s, want %s", got, 2*firstRedrive)
	}
	if got := backoff(1000); got != maxRedrive {
		t.Fatalf("backoff(1000) = %s, want %s", got, maxRedrive)
	}
}

func waitIdle(t *testing.T, s *service, id int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		running := s.running[id]
		s.mu.Unlock()
		if !running {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("delivery is still being driven")
		}
		time.Sleep(time.Millisecond)
	}
}
