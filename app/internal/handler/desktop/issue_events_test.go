package desktop

import (
	"context"
	"testing"
	"time"
)

func TestIssueEventsObserverStopsWithOwner(t *testing.T) {
	received := make(chan int64, 10)
	events, stop := StartIssueEvents(context.Background(), func(_ context.Context, name string, args ...any) {
		if name == issueEvent {
			received <- args[0].(int64)
		}
	})
	events.Notify(1)
	select {
	case got := <-received:
		if got != 1 {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("notification missing")
	}
	stop()
	events.Notify(2)
	select {
	case <-received:
		t.Fatal("event after owner stopped")
	default:
	}
}
