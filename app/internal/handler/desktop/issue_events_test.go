package desktop

import (
	"context"
	"testing"
	"time"
)

func TestIssueEventsObserverStopsWithOwner(t *testing.T) {
	received := make(chan string, 10)
	events, stop := StartIssueEvents(context.Background(), func(_ context.Context, name string, args ...any) {
		if name == issueEvent {
			received <- args[0].(string)
		}
	})
	events.Notify("issue-1")
	select {
	case got := <-received:
		if got != "issue-1" {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("notification missing")
	}
	stop()
	events.Notify("after-stop")
	select {
	case <-received:
		t.Fatal("event after owner stopped")
	default:
	}
}
