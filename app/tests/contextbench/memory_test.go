package main

import "testing"

// The targets of the approved context plan (AEP-PLAN-1, "Benchmark").
func TestProjectMemoryMeetsItsTargets(t *testing.T) {
	f := newTestFixture(t)
	var before, after totals
	for _, query := range f.queries {
		old, _, _, err := runQuery(t.Context(), f, query)
		if err != nil {
			t.Fatal(err)
		}
		found, _, _, err := runMemoryQuery(t.Context(), f, query)
		if err != nil {
			t.Fatal(err)
		}
		before.add(old.totals)
		after.add(found.totals)
		t.Logf("%s %-45q rank %d, was %d; %d bytes, was %d", query.ID, query.Text, found.FirstRelevantRank, old.FirstRelevantRank, found.DocumentReads.Bytes, old.DocumentReads.Bytes)
	}
	t.Logf("before %+v", before)
	t.Logf("after  %+v", after)
	if after.RelevantInTopFive*10 < after.Queries*9 {
		t.Errorf("%d of %d queries found their section in the first five", after.RelevantInTopFive, after.Queries)
	}
	if after.UnrequestedDraftResults != 0 || after.ForeignProjectResults != 0 {
		t.Errorf("unrequested drafts = %d, foreign results = %d", after.UnrequestedDraftResults, after.ForeignProjectResults)
	}
}
