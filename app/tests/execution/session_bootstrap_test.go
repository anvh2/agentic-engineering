package execution_test

import (
	"testing"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// A turn that resumes a session gets the bootstrap the session was created
// with, unchanged, as SessionInstructions; it is never new Instructions, so a
// harness that keeps it in its own session (Codex) does not see it twice, and
// Claude can re-apply it to a new process's system prompt (AEP-08 Attempt 2).
func TestResumedTurnCarriesTheStoredSessionBootstrap(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)

	for name, specs := range map[string]int{"assignee": 0, "reviewer": 1} {
		adapter := f.AssigneeAdapter()
		if specs == 1 {
			adapter = f.ReviewerAdapter()
		}
		got := adapter.Specs()
		if len(got) != 2 {
			t.Fatalf("%s: %d turns", name, len(got))
		}
		created, resumed := got[0], got[1]
		if created.Instructions == "" || created.SessionInstructions != "" {
			t.Fatalf("%s: a new session gets its bootstrap as Instructions only", name)
		}
		if resumed.NativeSessionID == "" || resumed.Instructions != "" || resumed.SessionInstructions != created.Instructions {
			t.Fatalf("%s: a resumed turn must carry the stored bootstrap unchanged and no new instructions", name)
		}
	}
}
