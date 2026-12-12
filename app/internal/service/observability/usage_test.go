package observability

import "testing"

func TestCumulativeDeltaNeverGuessesInvocationScope(t *testing.T) {
	ptr := func(n int64) *int64 { return &n }
	before := usageCounters{UncachedInput: ptr(100), CacheRead: ptr(200), Output: ptr(10)}
	after := usageCounters{UncachedInput: ptr(130), CacheRead: ptr(180), Output: ptr(20)}
	got := after.since(before)
	if got.UncachedInput == nil || *got.UncachedInput != 30 || got.CacheRead != nil || got.Output == nil || *got.Output != 10 || got.CacheWrite != nil {
		t.Fatalf("delta = %+v", got)
	}
	replay := before.since(before)
	if *replay.UncachedInput != 0 || *replay.CacheRead != 0 || *replay.Output != 0 {
		t.Fatal("replay counted twice")
	}
}
