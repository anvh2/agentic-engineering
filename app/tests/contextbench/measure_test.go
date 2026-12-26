package main

import (
	"testing"
	"time"
)

func TestQueryQualityAndBytesRepeatOnFreshFixtures(t *testing.T) {
	first, second := newTestFixture(t), newTestFixture(t)
	for _, query := range first.queries {
		a, _, _, err := runQuery(t.Context(), first, query)
		if err != nil {
			t.Fatalf("first fixture, %s: %v", query.ID, err)
		}
		b, _, _, err := runQuery(t.Context(), second, query)
		if err != nil {
			t.Fatalf("second fixture, %s: %v", query.ID, err)
		}
		if a != b {
			t.Errorf("%s yielded different quality or byte totals: %+v and %+v", query.ID, a, b)
		}
		if a.ForeignProjectResults != 0 {
			t.Errorf("%s returned %d foreign project results", query.ID, a.ForeignProjectResults)
		}
	}
}

func TestLatencyPercentiles(t *testing.T) {
	samples := []time.Duration{20 * time.Microsecond, 6 * time.Microsecond, 12 * time.Microsecond, 8 * time.Microsecond}
	if got := percentiles(samples); got.MedianUS != 10 || got.P95US != 20 {
		t.Errorf("percentiles = %+v, want median 10 µs and p95 20 µs", got)
	}
}
