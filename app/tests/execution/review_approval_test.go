package execution_test

import (
	"context"
	"slices"
	"testing"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestApprovalWithUnmatchedCommandReachesReviewAfterOneTurn(t *testing.T) {
	for _, text := range []string{"go test ./unobserved passed; go vet ./another passed", `[{"id":"AC-1","status":"PASSED","command":"go test ./not-observed"}]`, "Inspected Unicode 界\nNo command was needed."} {
		t.Run(text, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: "Review the change described here."})
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, text, nil))
			f.Start(t)
			view := f.Wait(t, workflowapi.PhaseInReview)
			if !slices.Equal(purposesOf(view), []string{"implement", "review"}) || view.ReviewRounds != 1 || view.ApprovedReview == "" {
				t.Fatalf("approval: %+v", view)
			}
			if len(view.Reviews) != 1 || view.Reviews[0].Verification != text {
				t.Fatalf("verification changed: %+v", view.Reviews)
			}
			if _, err := f.Service.Accept(context.Background(), f.IssueID, "accepted after review"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func purposesOf(view workflowapi.Execution) []string {
	var purposes []string
	for _, run := range view.Runs {
		purposes = append(purposes, run.Purpose)
	}
	return purposes
}
