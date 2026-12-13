package workflow

import (
	"slices"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
)

func attributeLegacyRuns(view *workflowapi.Execution, attempts map[string]int) {
	for i := range view.Runs {
		if view.Runs[i].Attempt == 0 {
			view.Runs[i].Attempt = attempts[view.Runs[i].TurnID]
		}
	}
}

func belongsToAttempt(run workflowapi.Run, attempt int) bool {
	return run.Attempt == attempt
}

func currentRuns(view workflowapi.Execution) []workflowapi.Run {
	return slices.DeleteFunc(slices.Clone(view.Runs), func(r workflowapi.Run) bool { return !belongsToAttempt(r, view.Attempt) })
}

func applyScope(view *workflowapi.Execution) {
	var current, historical []workflowapi.Run
	for i := range view.Runs {
		run := &view.Runs[i]
		run.Current = belongsToAttempt(*run, view.Attempt)
		if run.Current {
			current = append(current, *run)
		} else {
			historical = append(historical, *run)
		}
	}
	view.Metrics = workflowapi.Metrics{Current: aggregate(current), Historical: aggregate(historical)}
}

func aggregate(runs []workflowapi.Run) workflowapi.Aggregate {
	a := workflowapi.Aggregate{Turns: len(runs), Purposes: []workflowapi.PurposeCount{}}
	index := map[string]int{}
	for _, run := range runs {
		i, seen := index[run.Purpose]
		if !seen {
			i = len(a.Purposes)
			index[run.Purpose] = i
			a.Purposes = append(a.Purposes, workflowapi.PurposeCount{Purpose: run.Purpose})
		}
		a.Purposes[i].Turns++
		if run.State == "running" || run.State == "RUNNING" {
			continue
		}
		a.Finished++
		if len(run.Usage) == 0 {
			continue
		}
		partial := false
		for _, u := range run.Usage {
			partial = partial || u.Partial
		}
		if partial {
			a.Partial++
		} else {
			a.Reported++
		}
		for _, u := range run.Usage {
			a.Input += value(u.InputTokens)
			a.CacheRead += value(u.CacheRead)
			a.CacheWrite += value(u.CacheWrite)
			a.Output += value(u.Output)
		}
	}
	return a
}
