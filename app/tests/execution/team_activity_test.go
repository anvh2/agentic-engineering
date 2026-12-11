package execution_test

import (
	"context"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestTeamActivityCountsEachAgentsRecordedRuns(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	ctx := context.Background()
	activity, err := f.DB.TeamAgentActivity(ctx)
	if err != nil || len(activity) != 0 {
		t.Fatalf("activity before any run = %+v, %v", activity, err)
	}

	view := runToReview(t, f)
	issue := boardIssue(t, f)
	want := map[string]int{}
	for _, run := range view.Runs {
		want[run.AgentID]++
	}
	if want[issue.Assignee] == 0 || want[issue.Reviewer] == 0 {
		t.Fatalf("both agents must have run: %+v", view.Runs)
	}
	for _, stage := range []string{"after the run", "after restart"} {
		if stage == "after restart" {
			f.Restart(t)
		}
		activity, err = f.DB.TeamAgentActivity(ctx)
		if err != nil || len(activity) != len(want) {
			t.Fatalf("%s: activity = %+v, %v", stage, activity, err)
		}
		for _, entry := range activity {
			if entry.Runs != want[entry.AgentID] {
				t.Fatalf("%s: agent %s has %d runs, want %d", stage, entry.AgentID, entry.Runs, want[entry.AgentID])
			}
			if _, err := time.Parse(time.RFC3339Nano, entry.LastActive); err != nil {
				t.Fatalf("%s: last active %q: %v", stage, entry.LastActive, err)
			}
		}
	}
}
