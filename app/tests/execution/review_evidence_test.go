package execution_test

import (
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// claimed is a turn that changes a file, runs commands and reports that the
// tests passed, whatever they did.
func claimed(f *execfixture.Fixture, files map[string]string, events ...agent.Event) agentmock.Response {
	response := f.Implement(files)
	response.Events = events
	response.Result.FinalText = "Updated the greeting. `go test ./...` passes and so does `npm test`."
	return response
}

func TestTheReviewerGetsTheRuntimesTestEvidence(t *testing.T) {
	edit := agentmock.EditEvents(9, "hello.txt")
	cases := []struct {
		name   string
		events []agent.Event
		wants  []string
	}{
		{name: "failed", events: failingTests(agent.Claude), wants: []string{
			"- go test ./...: failed (exit 1) [assignee]", "The last observed run of a test FAILED", "did not observe: npm test."}},
		{name: "passed", events: passingTests(agent.Claude), wants: []string{"- go test ./...: passed [assignee]", "did not observe: npm test."}},
		{name: "stale", events: append(passingTests(agent.Claude), edit...), wants: []string{
			"- go test ./...: passed, before later file changes (stale) [assignee]", "no test result covers this change as it is now"}},
		{name: "missing", wants: []string{"No test run was observed for this change.", "did not observe: go test ./...; npm test."}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria})
			f.AssigneeAdapter().Queue(claimed(f, change, tc.events...))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), nil))
			f.Start(t)
			view := f.Wait(t, models.ExecutionPhaseInReview)
			prompt := f.ReviewerAdapter().Specs()[0].Prompt
			requireContains(t, prompt, append(tc.wants, "Checks the runtime observed", "`npm test`")...)
			if want := executionapi.TestState(strings.ToUpper(tc.name)); view.Verification.Tests != want {
				t.Fatalf("the Owner sees tests %s, want %s: %+v", view.Verification.Tests, want, view.Verification)
			}
			if strings.Contains(f.AssigneeAdapter().Specs()[0].Prompt, "Checks the runtime observed") {
				t.Fatal("the assignee's first turn has nothing to report")
			}
		})
	}
}

func TestAReviewersOwnRunSettlesAFailedTest(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(claimed(f, change, failingTests(agent.Claude)...))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, "The test fails.", failingTests(agent.Codex)))
	f.AssigneeAdapter().Queue(claimed(f, map[string]string{"0/hello.txt": "fixed\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	requireContains(t, f.ReviewerAdapter().Specs()[1].Prompt, "- go test ./...: failed (exit 1) [reviewer]")
	if view.Verification.Tests != executionapi.TestStatePassed || len(view.Verification.Checks) != 1 || view.Verification.Checks[0].Duty != models.DutyReviewer {
		t.Fatalf("verification = %+v", view.Verification)
	}
	requireContains(t, onlySummary(t, f, view), "Tests observed by the runtime: the last runs passed.")
}
