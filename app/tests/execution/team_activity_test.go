package execution_test

import (
	"context"
	"testing"

	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestTeamActivityCountsEachAgentsRecordedRuns(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	ctx := context.Background()
	activity, err := f.DB.AgentActivity(ctx)
	if err != nil || len(activity) != 0 {
		t.Fatalf("activity before any run = %+v, %v", activity, err)
	}

	view := runToReview(t, f)
	issue := boardIssue(t, f)
	want := map[int64]int{}
	for _, run := range view.Runs {
		want[run.Participant.AgentID]++
	}
	if want[*issue.AssigneeID] == 0 || want[*issue.ReviewerID] == 0 {
		t.Fatalf("both agents must have run: %+v", view.Runs)
	}
	for _, stage := range []string{"after the run", "after restart"} {
		if stage == "after restart" {
			f.Restart(t)
		}
		activity, err = f.DB.AgentActivity(ctx)
		if err != nil || len(activity) != len(want) {
			t.Fatalf("%s: activity = %+v, %v", stage, activity, err)
		}
		for _, entry := range activity {
			if entry.Runs != want[entry.AgentID] {
				t.Fatalf("%s: agent %d has %d runs, want %d", stage, entry.AgentID, entry.Runs, want[entry.AgentID])
			}
			if entry.LastActive.IsZero() {
				t.Fatalf("%s: agent %d has no last active time", stage, entry.AgentID)
			}
		}
	}
}
