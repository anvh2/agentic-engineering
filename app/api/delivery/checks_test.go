package delivery

import "testing"

func TestHostedRepositoryString(t *testing.T) {
	if got := (HostedRepository{Owner: "o", Name: "n"}).String(); got != "o/n" {
		t.Fatalf("String() = %q", got)
	}
}

func TestCancelledChecksAreNeverFailures(t *testing.T) {
	counts := CountChecks([]PullRequestCheck{{Status: "COMPLETED", Conclusion: "CANCELLED"}, {Status: "COMPLETED", Conclusion: "CANCELLED"}})
	if counts.Failure != 0 || counts.Cancelled != 2 {
		t.Fatalf("counts = %+v", counts)
	}
}

func TestCountChecksSortsEachCheckIntoOneOutcome(t *testing.T) {
	for conclusion, want := range map[string]CheckCounts{
		"SUCCESS":   {Success: 1},
		"FAILURE":   {Failure: 1},
		"TIMED_OUT": {Failure: 1},
		"CANCELLED": {Cancelled: 1},
		"STALE":     {Cancelled: 1},
		"SKIPPED":   {Skipped: 1},
		"NEUTRAL":   {Skipped: 1},
		"EXPECTED":  {Pending: 1},
		"":          {Pending: 1},
	} {
		if got := CountChecks([]PullRequestCheck{{Status: "COMPLETED", Conclusion: conclusion}}); got != want {
			t.Errorf("%q: counts = %+v, want %+v", conclusion, got, want)
		}
	}
	running := []PullRequestCheck{{Status: "IN_PROGRESS", Conclusion: "SUCCESS"}}
	if got := CountChecks(running); got != (CheckCounts{Pending: 1}) {
		t.Errorf("a running check: counts = %+v", got)
	}
}
