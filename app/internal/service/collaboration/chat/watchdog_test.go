package chat

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
)

func watch(t *testing.T, silence time.Duration) (*watchdog, func() error) {
	t.Helper()
	var cause atomic.Value
	dog := startWatchdog(silence, func(err error) { cause.CompareAndSwap(nil, err) })
	t.Cleanup(dog.stop)
	return dog, func() error {
		if err, ok := cause.Load().(error); ok {
			return err
		}
		return nil
	}
}

func eventually(t *testing.T, fired func() error) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := fired(); err != nil {
			if !errors.Is(err, errSilent) {
				t.Fatalf("cause = %v", err)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the watchdog never fired")
}

func TestTheWatchdogStopsASilentTurn(t *testing.T) {
	_, fired := watch(t, 20*time.Millisecond)
	eventually(t, fired)
}

func TestAgentActivityKeepsTheTurnAlive(t *testing.T) {
	dog, fired := watch(t, 60*time.Millisecond)
	for range 10 {
		time.Sleep(20 * time.Millisecond)
		dog.observe(acpclient.Update{Text: "working"})
	}
	if err := fired(); err != nil {
		t.Fatalf("an active turn was stopped: %v", err)
	}
	eventually(t, fired)
}

func TestWaitingForTheOwnerIsNotSilence(t *testing.T) {
	dog, fired := watch(t, 20*time.Millisecond)
	dog.observe(acpclient.Update{Permission: &acpclient.PermissionRequest{ID: "p"}})
	dog.observe(acpclient.Update{Decision: &acpclient.DecisionRequest{ID: "d"}})
	time.Sleep(100 * time.Millisecond)
	if err := fired(); err != nil || !dog.waiting() {
		t.Fatalf("a turn waiting for the Owner was stopped: %v, waiting %v", err, dog.waiting())
	}
	dog.observe(acpclient.Update{PermissionResolved: &acpclient.PermissionResolution{ID: "p"}})
	time.Sleep(100 * time.Millisecond)
	if err := fired(); err != nil {
		t.Fatalf("one request was still open: %v", err)
	}
	dog.observe(acpclient.Update{DecisionResolved: &acpclient.DecisionResolution{ID: "d"}})
	if dog.waiting() {
		t.Fatal("still waiting after both answers")
	}
	eventually(t, fired)
}

func TestAStoppedOrDisabledWatchdogNeverFires(t *testing.T) {
	dog, fired := watch(t, 20*time.Millisecond)
	dog.stop()
	dog.observe(acpclient.Update{Text: "late"})
	dog.touch()
	off, offFired := watch(t, 0)
	off.observe(acpclient.Update{Text: "x"})
	time.Sleep(80 * time.Millisecond)
	if fired() != nil || offFired() != nil {
		t.Fatal("a stopped or disabled watchdog fired")
	}
	var none *watchdog
	none.observe(acpclient.Update{})
	none.touch()
	none.stop()
	if none.waiting() {
		t.Fatal("a missing watchdog reports waiting")
	}
}
