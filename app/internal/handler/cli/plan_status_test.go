package cli

import (
	"encoding/json"
	"strings"
	"testing"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// withPlan stores plan AEP-PLAN-1 over issues 1 (reviewed, waiting for the
// Director), 3 (never started, waits for 1) and 4 (failed with attempts
// left), and a design document AEP-DESIGN-1.
func withPlan(h *harness) {
	dev, rev := int64(7), int64(8)
	for _, title := range []string{"Dependent", "Failing"} {
		issue := h.backend.seed(1, title, models.IssueStatusTodo)
		h.backend.mu.Lock()
		h.backend.issues[issue.ID-1].AssigneeID, h.backend.issues[issue.ID-1].ReviewerID = &dev, &rev
		h.backend.mu.Unlock()
	}
	h.docs.mu.Lock()
	h.docs.documents = append(h.docs.documents,
		documentapi.Document{Summary: documentapi.Summary{Document: models.Document{ID: 40, Key: "AEP-PLAN-1", ProjectID: 1, Type: models.DocumentTypePlan, Title: "Retry", Revision: 2, ApprovedRevision: 1, Orchestration: models.OrchestrationRunning}},
			Issues: []documentapi.Issue{
				{ID: 1, Key: "AEP-1", Title: "Schema", Status: models.IssueStatusInReview},
				{ID: 3, Key: "AEP-3", Title: "Dependent", Status: models.IssueStatusTodo, DependsOn: []string{"AEP-1"}},
				{ID: 4, Key: "AEP-4", Title: "Failing", Status: models.IssueStatusInProgress},
			}},
		documentapi.Document{Summary: documentapi.Summary{Document: models.Document{ID: 41, Key: "AEP-DESIGN-1", ProjectID: 1, Type: models.DocumentTypeDesign, Title: "Audit", Revision: 1}}},
	)
	h.docs.contents[40] = []string{"# Retry", "# Retry v2"}
	h.docs.contents[41] = []string{"# Audit"}
	h.docs.mu.Unlock()
	h.runs.mu.Lock()
	h.runs.byIssue[1] = executionapi.Execution{Execution: models.Execution{ID: 201, IssueID: 1, Phase: models.ExecutionPhaseInReview,
		Metadata: models.ExecutionMetadata{Verdict: models.ReviewVerdictApproved, ReviewRounds: 2}}, Attempt: 1, AttemptsLeft: 2}
	h.runs.byIssue[4] = executionapi.Execution{Execution: models.Execution{ID: 202, IssueID: 4, Phase: models.ExecutionPhaseFailed}, Attempt: 2, AttemptsLeft: 1}
	h.runs.mu.Unlock()
}

func TestPlanStatusReadsEveryIssueAndNamesTheNextStep(t *testing.T) {
	h := newHarness(t)
	withPlan(h)
	code, stdout, stderr := h.run(t, projectAgent, "documents", "status", "AEP-PLAN-1", "--json")
	if code != 0 {
		t.Fatalf("status = %d, %q", code, stderr)
	}
	var result PlanStatusResult
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatal(err)
	}
	plan := result.Plan
	if plan.Key != "AEP-PLAN-1" || plan.ApprovedRevision != 1 || plan.Revision != 2 || plan.Orchestration != "RUNNING" || len(plan.Issues) != 3 || plan.Done != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	reviewed, dependent, failing := plan.Issues[0], plan.Issues[1], plan.Issues[2]
	if !reviewed.Reviewed || reviewed.Execution != 201 || reviewed.ReviewRound != 2 || !strings.Contains(reviewed.Next, "integrate") {
		t.Fatalf("reviewed issue = %+v", reviewed)
	}
	if dependent.Execution != 0 || dependent.Assignee != "dev" || dependent.Reviewer != "rev" || len(dependent.Waiting) != 1 ||
		!strings.Contains(dependent.Next, "--after-review") {
		t.Fatalf("dependent issue = %+v", dependent)
	}
	if failing.Phase != "FAILED" || failing.AttemptsLeft != 1 || !strings.Contains(failing.Next, "--continue") {
		t.Fatalf("failed issue = %+v", failing)
	}

	code, stdout, _ = h.run(t, projectAgent, "documents", "status", "AEP-PLAN-1")
	if code != 0 || !strings.Contains(stdout, "revision 1 approved, revision 2 awaits approval") || !strings.Contains(stdout, "AEP-3") || len(stdout) > 2048 {
		t.Fatalf("plain status = %d, %d bytes, %q", code, len(stdout), stdout)
	}
}

func TestPlanStatusShowsTheHomeConversationAndItsUndeliveredNotes(t *testing.T) {
	h := newHarness(t)
	withPlan(h)
	code, stdout, stderr := h.run(t, projectAgent, "documents", "status", "AEP-PLAN-1")
	if code != 0 || !strings.Contains(stdout, "no conversation: the Owner gives it one in Documents") || !strings.Contains(stdout, "follow-ups off · 0 of 12") {
		t.Fatalf("status without a home = %d, %q, %q", code, stdout, stderr)
	}
	var notes []documentapi.Note
	for _, issue := range []string{"AEP-1", "AEP-2", "AEP-3", "AEP-4", "AEP-5", "AEP-6"} {
		notes = append(notes, documentapi.Note{Key: issue, Issue: issue, Kind: "failed", Text: "AEP-PLAN-1: " + issue + " failed."})
	}
	h.docs.mu.Lock()
	h.docs.followUps = map[int64]documentapi.FollowUp{40: {DocumentID: 40, State: models.FollowUpsOn, Today: 3, Cap: 12, Notes: notes,
		Home: documentapi.Conversation{ID: 9, AgentID: 7, AgentName: "Alex", Title: "Retry work"}}}
	h.docs.mu.Unlock()
	code, stdout, stderr = h.run(t, projectAgent, "documents", "status", "AEP-PLAN-1")
	if code != 0 || !strings.Contains(stdout, `conversation 9 "Retry work" with Alex`) || !strings.Contains(stdout, "follow-ups on · 3 of 12 automatic turns today · 6 notes not delivered") {
		t.Fatalf("status = %d, %q, %q", code, stdout, stderr)
	}
	// The plain output lists the latest notes only.
	if strings.Contains(stdout, "AEP-1 failed.") || !strings.Contains(stdout, "AEP-6 failed.") {
		t.Fatalf("listed notes = %q", stdout)
	}
	code, stdout, stderr = h.run(t, projectAgent, "documents", "status", "AEP-PLAN-1", "--json")
	var result PlanStatusResult
	if err := json.Unmarshal([]byte(stdout), &result); code != 0 || err != nil {
		t.Fatalf("status = %d, %v, %q", code, err, stderr)
	}
	plan := result.Plan
	if plan.Home == nil || plan.Home.ConversationID != 9 || plan.Home.Agent != "Alex" || plan.FollowUps != "ON" || plan.FollowUpsToday != 3 || plan.FollowUpCap != 12 || len(plan.Undelivered) != 6 {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestPlanStatusIsForPlansOfTheGrantProjectOnly(t *testing.T) {
	h := newHarness(t)
	withPlan(h)
	if code, _, stderr := h.run(t, projectAgent, "documents", "status", "AEP-DESIGN-1"); code == 0 || !strings.Contains(stderr, "not a plan") {
		t.Fatalf("status of a design document = %d, %q", code, stderr)
	}
	other := Scope{AgentID: 7, ProjectID: 2, Label: "test"}
	if code, _, _ := h.run(t, other, "documents", "status", "AEP-PLAN-1"); code != ExitNotFound {
		t.Fatalf("another project's plan = %d, want not found", code)
	}
}

func TestNextStepCoversTheIssueStates(t *testing.T) {
	reviewed := map[string]bool{"AEP-1": true}
	cases := []struct {
		row  PlanIssueStatus
		want string
	}{
		{PlanIssueStatus{Status: "DONE"}, ""},
		{PlanIssueStatus{Status: "IN_PROGRESS", Execution: 1, Active: true, Phase: "RUNNING"}, ""},
		{PlanIssueStatus{Status: "IN_PROGRESS", Execution: 1, Phase: "FAILED"}, "Director: attempts used up"},
		{PlanIssueStatus{Status: "IN_PROGRESS", Execution: 1, Phase: "STOPPED", AttemptsLeft: 2}, "Lead: read the conversation"},
		{PlanIssueStatus{Status: "TODO"}, "Lead: assign"},
		{PlanIssueStatus{Status: "TODO", Assignee: "a", Reviewer: "b"}, "Antra starts it"},
		{PlanIssueStatus{Status: "TODO", Assignee: "a", Reviewer: "b", Waiting: []string{"AEP-2"}}, "Waits for AEP-2"},
		{PlanIssueStatus{Status: "TODO", Assignee: "a", Reviewer: "b", Waiting: []string{"AEP-1"}}, "issue start --after-review"},
	}
	for _, c := range cases {
		if got := nextStep(c.row, models.OrchestrationRunning, reviewed); !strings.Contains(got, c.want) || (c.want == "" && got != "") {
			t.Errorf("nextStep(%+v) = %q, want %q", c.row, got, c.want)
		}
	}
	if got := nextStep(PlanIssueStatus{Status: "TODO", Assignee: "a", Reviewer: "b"}, models.OrchestrationPaused, reviewed); !strings.Contains(got, "resume") {
		t.Errorf("paused plan next = %q", got)
	}
}
