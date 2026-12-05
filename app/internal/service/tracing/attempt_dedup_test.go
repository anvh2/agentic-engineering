package tracing

import (
	"strconv"
	"testing"
)

func TestAttemptRecentUIDMemoryIsBounded(t *testing.T) {
	a := &Attempt{sent: map[string]uint64{}}
	for i := 0; i < 2048; i++ {
		if !a.once(strconv.Itoa(i)) {
			t.Fatalf("new UID %d rejected", i)
		}
	}
	if len(a.sent) != 512 || len(a.sentOrder) != 512 {
		t.Fatalf("recent UID memory grew: map=%d order=%d", len(a.sent), len(a.sentOrder))
	}
	if a.once("2047") {
		t.Fatal("recent duplicate accepted")
	}
	if !a.once("0") { // durable store handles replays outside the recent window
		t.Fatal("old UID did not reach persistence boundary")
	}
	a.unmark("0")
	if !a.once("0") {
		t.Fatal("rejected submission could not retry")
	}
	if len(a.sent) > 512 || len(a.sentOrder) != 512 {
		t.Fatal("retry bypassed recent UID bound")
	}
}
