package execution_test

import (
	"context"
	"slices"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestApprovalWithUnmatchedCommandReachesReviewAfterOneTurn(t *testing.T) {
	for _, text := range []string{"go test ./unobserved passed; go vet ./another passed", `[{"id":"AC-1","status":"PASSED","command":"go test ./not-observed"}]`, "Inspected Unicode 界\nNo command was needed."} {
		t.Run(text, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: "Review the change described here."})
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, text, nil))
			f.Start(t)
			view := f.Wait(t, models.ExecutionPhaseInReview)
			if !slices.Equal(purposesOf(view), []string{"implement", "review"}) || view.Metadata.ReviewRounds != 1 || view.Metadata.ApprovedReview == "" {
				t.Fatalf("approval: %+v", view)
			}
			reviews := f.Reviews(t, view.IssueID)
			if len(reviews) != 1 || reviews[0].Metadata.Review == nil || reviews[0].Metadata.Review.Verification != text {
				t.Fatalf("verification changed: %+v", reviews)
			}
			if _, err := f.Service.Accept(context.Background(), f.IssueID, "accepted after review"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func purposesOf(view executionapi.Execution) []string {
	var purposes []string
	for _, run := range view.Runs {
		purposes = append(purposes, purposeOf(run))
	}
	return purposes
}

func purposeOf(run executionapi.Turn) string {
	switch {
	case run.Trigger == models.TurnTriggerHuman:
		return "respond to Director"
	case run.Participant.Duty == models.DutyReviewer:
		return "review"
	case run.Trigger == models.TurnTriggerStart:
		return "implement"
	}
	return "revise"
}
