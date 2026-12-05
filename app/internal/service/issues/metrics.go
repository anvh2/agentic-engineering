package issues

import "slices"

// Aggregate totals the runs of one scope of an execution. Tokens are what the
// providers reported; Finished counts the turns that ended and Reported those of
// them that carried a usage record, so a partial total says what it covers.
type Aggregate struct {
	Turns      int            `json:"turns"`
	Purposes   []PurposeCount `json:"purposes"`
	Finished   int            `json:"finished"`
	Reported   int            `json:"reported"`
	Input      int64          `json:"inputTokens"` // includes cache reads and writes
	CacheRead  int64          `json:"cacheRead"`
	CacheWrite int64          `json:"cacheWrite"`
	Output     int64          `json:"outputTokens"`
}

// PurposeCount is the number of turns that served one purpose, in first-seen order.
type PurposeCount struct {
	Purpose string `json:"purpose"`
	Turns   int    `json:"turns"`
}

// Metrics separates the current attempt from the attempts before it. The runs,
// commands and activity of earlier attempts stay in the view as evidence; only
// the totals are scoped. The backend owns this definition so that every
// projection (summary, sidebar, report) reports the same numbers.
type Metrics struct {
	Current    Aggregate `json:"current"`
	Historical Aggregate `json:"historical"`
}

// attributeLegacyRuns tags the runs of an execution recorded before runs carried
// their attempt. Runs before the current worktrees belong to an earlier attempt;
// the rest are taken to belong to the current one, which is what the totals
// counted before.
func attributeLegacyRuns(view *Execution, priorRuns int) {
	for i := range view.Runs {
		if view.Runs[i].Attempt != 0 {
			continue
		}
		if i < priorRuns {
			view.Runs[i].Attempt = max(view.FirstAttempt-1, 1)
		} else {
			view.Runs[i].Attempt = view.Attempt
		}
	}
}

// belongsToAttempt reports whether a run counts toward the view's current
// attempt. A run with no recorded attempt is current: it predates attribution
// and attributeLegacyRuns has not placed it earlier.
func belongsToAttempt(run Run, attempt int) bool {
	return run.Attempt == 0 || run.Attempt == attempt
}

// currentRuns returns the runs of the view's current attempt.
func currentRuns(view Execution) []Run {
	return slices.DeleteFunc(slices.Clone(view.Runs), func(r Run) bool { return !belongsToAttempt(r, view.Attempt) })
}

// applyScope marks each run as current or historical and totals both scopes.
func applyScope(view *Execution) {
	var current, historical []Run
	for i := range view.Runs {
		run := &view.Runs[i]
		run.Current = belongsToAttempt(*run, view.Attempt)
		if run.Current {
			current = append(current, *run)
		} else {
			historical = append(historical, *run)
		}
	}
	view.Metrics = Metrics{Current: aggregate(current), Historical: aggregate(historical)}
}

func aggregate(runs []Run) Aggregate {
	a := Aggregate{Turns: len(runs), Purposes: []PurposeCount{}}
	index := map[string]int{}
	for _, run := range runs {
		i, seen := index[run.Purpose]
		if !seen {
			i = len(a.Purposes)
			index[run.Purpose] = i
			a.Purposes = append(a.Purposes, PurposeCount{Purpose: run.Purpose})
		}
		a.Purposes[i].Turns++
		if run.State == "running" || run.State == "RUNNING" {
			continue
		}
		a.Finished++
		if len(run.Usage) == 0 {
			continue
		}
		a.Reported++
		for _, u := range run.Usage {
			a.Input += value(u.InputTokens)
			a.CacheRead += value(u.CacheRead)
			a.CacheWrite += value(u.CacheWrite)
			a.Output += value(u.Output)
		}
	}
	return a
}
