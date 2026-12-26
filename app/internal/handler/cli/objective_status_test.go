package cli

import (
	"encoding/json"
	"strings"
	"testing"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// withObjective stores objective AEP-OBJ-1 with plan AEP-PLAN-1 over issues 1
// (reviewed, not integrated), 3 (never started, waits for 1) and 4 (failed
// with attempts left), and a design document AEP-DESIGN-1.
func withObjective(h *harness) {
	dev, rev := int64(7), int64(8)
	id := h.goals.add(1, "Retry")
	h.goals.approve(id)
	h.goals.change(id, func(o *objectiveapi.Objective) {
		o.Plan, o.Stage, o.ChangePending = "AEP-PLAN-1", objectiveapi.StageInProgress, true
		o.Progress = objectiveapi.Progress{Total: 3, Reviewed: 1}
		o.Issues = []objectiveapi.Issue{
			{
				ID:          1,
				Key:         "AEP-1",
				Title:       "Schema",
				Status:      models.IssueStatusInReview,
				Planned:     true,
				AssigneeID:  &dev,
				ReviewerID:  &rev,
				ExecutionID: 201,
				Phase:       models.ExecutionPhaseInReview,
				Verdict:     models.ReviewVerdictApproved,
				Reviewed:    true,
			},
			{
				ID:         3,
				Key:        "AEP-3",
				Title:      "Dependent",
				Status:     models.IssueStatusTodo,
				Planned:    true,
				AssigneeID: &dev,
				ReviewerID: &rev,
				DependsOn:  []string{"AEP-1"},
				Waiting:    []string{"AEP-1"},
			},
			{
				ID:          4,
				Key:         "AEP-4",
				Title:       "Failing",
				Status:      models.IssueStatusInProgress,
				Planned:     true,
				AssigneeID:  &dev,
				ReviewerID:  &rev,
				ExecutionID: 202,
				Phase:       models.ExecutionPhaseFailed,
			},
		}
	})
	plan := models.Document{
		ID:               40,
		Key:              "AEP-PLAN-1",
		ProjectID:        1,
		Type:             models.DocumentTypePlan,
		Title:            "Retry plan",
		Revision:         2,
		ApprovedRevision: 1,
	}
	design := models.Document{
		ID:        41,
		Key:       "AEP-DESIGN-1",
		ProjectID: 1,
		Type:      models.DocumentTypeDesign,
		Title:     "Audit",
		Revision:  1,
	}
	h.docs.mu.Lock()
	h.docs.documents = append(h.docs.documents,
		documentapi.Document{Summary: documentapi.Summary{Document: plan, ObjectiveKey: "AEP-OBJ-1"}},
		documentapi.Document{Summary: documentapi.Summary{Document: design}})
	h.docs.contents[40] = []string{"# Retry", "# Retry v2"}
	h.docs.contents[41] = []string{"# Audit"}
	h.docs.mu.Unlock()
	reviewed := models.Execution{ID: 201, IssueID: 1, Phase: models.ExecutionPhaseInReview, Metadata: models.ExecutionMetadata{Verdict: models.ReviewVerdictApproved, ReviewRounds: 2}}
	failed := models.Execution{ID: 202, IssueID: 4, Phase: models.ExecutionPhaseFailed}
	h.runs.mu.Lock()
	h.runs.byIssue[1] = executionapi.Execution{Execution: reviewed, Attempt: 1, AttemptsLeft: 2}
	h.runs.byIssue[4] = executionapi.Execution{Execution: failed, Attempt: 2, AttemptsLeft: 1}
	h.runs.mu.Unlock()
}

func TestStatusReadsEveryIssueAndNamesTheNextStep(t *testing.T) {
	h := newHarness(t)
	withObjective(h)
	code, stdout, stderr := h.run(t, projectAgent, "objective", "status", "AEP-OBJ-1", "--json")
	var result ObjectiveStatusResult
	if err := json.Unmarshal([]byte(stdout), &result); code != 0 || err != nil {
		t.Fatalf("status = %d, %v, %q", code, err, stderr)
	}
	got := result.Objective
	if got.Key != "AEP-OBJ-1" || got.Stage != "IN_PROGRESS" || got.Orchestration != "RUNNING" || !got.ChangePending || len(got.Issues) != 3 || got.Progress.Reviewed != 1 {
		t.Fatalf("objective = %+v", got)
	}
	reviewed, dependent, failing := got.Issues[0], got.Issues[1], got.Issues[2]
	if !reviewed.Reviewed || reviewed.Integrated || reviewed.Execution != 201 || reviewed.ReviewRound != 2 || !strings.Contains(reviewed.Next, "issue integrate AEP-1") {
		t.Fatalf("reviewed issue = %+v", reviewed)
	}
	if dependent.Execution != 0 || dependent.Assignee != "dev" || dependent.Reviewer != "rev" || len(dependent.Waiting) != 1 || !strings.Contains(dependent.Next, "integrate AEP-1") {
		t.Fatalf("dependent issue = %+v", dependent)
	}
	if failing.Phase != "FAILED" || failing.AttemptsLeft != 1 || !strings.Contains(failing.Next, "--continue") {
		t.Fatalf("failed issue = %+v", failing)
	}
	code, stdout, _ = h.run(t, projectAgent, "objective", "status", "AEP-OBJ-1")
	if code != 0 || !strings.Contains(stdout, "a material change awaits the Owner's approval") || !strings.Contains(stdout, "AEP-3") || len(stdout) > 2048 {
		t.Fatalf("plain status = %d, %d bytes, %q", code, len(stdout), stdout)
	}
}

func TestStatusShowsThePrimaryConversationAndItsUndeliveredNotes(t *testing.T) {
	h := newHarness(t)
	withObjective(h)
	code, stdout, stderr := h.run(t, projectAgent, "objective", "status", "AEP-OBJ-1")
	if code != 0 || !strings.Contains(stdout, "no conversation: the Owner gives it one") || !strings.Contains(stdout, "0 of 12") {
		t.Fatalf("status without a conversation = %d, %q, %q", code, stdout, stderr)
	}
	var notes []objectiveapi.Note
	for _, issue := range []string{"AEP-1", "AEP-2", "AEP-3", "AEP-4", "AEP-5", "AEP-6"} {
		notes = append(notes, objectiveapi.Note{Key: issue, Issue: issue, Kind: "failed", Text: "AEP-OBJ-1: " + issue + " failed."})
	}
	h.goals.mu.Lock()
	h.goals.followUps = map[int64]objectiveapi.FollowUp{1: {
		ObjectiveID: 1,
		State:       models.FollowUpsOn,
		Today:       3,
		Cap:         12,
		Notes:       notes,
	}}
	h.goals.objectives[0].Conversation = documentapi.Conversation{ID: 9, AgentID: 7, AgentName: "Alex", Title: "Retry work"}
	h.goals.mu.Unlock()
	code, stdout, stderr = h.run(t, projectAgent, "objective", "status", "AEP-OBJ-1")
	if code != 0 || !strings.Contains(stdout, `conversation 9 "Retry work" with Alex`) || !strings.Contains(stdout, "follow-ups on · 3 of 12 automatic turns today · 6 notes not delivered") {
		t.Fatalf("status = %d, %q, %q", code, stdout, stderr)
	}
	if strings.Contains(stdout, "AEP-OBJ-1: AEP-1 failed.") || !strings.Contains(stdout, "AEP-OBJ-1: AEP-6 failed.") {
		t.Fatalf("status lists other notes than the latest %d: %q", shownNotes, stdout)
	}
}

func TestPlanStatusKeepsItsOlderFields(t *testing.T) {
	h := newHarness(t)
	withObjective(h)
	h.goals.change(1, func(o *objectiveapi.Objective) {
		o.Conversation = documentapi.Conversation{ID: 9, AgentName: "Alex", Title: "Retry work"}
	})
	code, stdout, stderr := h.run(t, projectAgent, "documents", "status", "AEP-PLAN-1", "--json")
	var result struct {
		Plan struct {
			Key              string `json:"key"`
			Title            string `json:"title"`
			Revision         int64  `json:"revision"`
			ApprovedRevision int64  `json:"approved_revision"`
			Orchestration    string `json:"orchestration"`
			Objective        string `json:"objective"`
			Done             *int   `json:"done"`
			Home             struct {
				ConversationID int64  `json:"conversation_id"`
				Agent          string `json:"agent"`
			} `json:"home"`
			Issues []struct {
				Key string `json:"key"`
			} `json:"issues"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); code != 0 || err != nil {
		t.Fatalf("status = %d, %v, %q", code, err, stderr)
	}
	plan := result.Plan
	if plan.Key != "AEP-PLAN-1" || plan.Title != "Retry plan" || plan.Revision != 2 || plan.ApprovedRevision != 1 || plan.Orchestration != "RUNNING" ||
		plan.Objective != "AEP-OBJ-1" || plan.Done == nil || plan.Home.ConversationID != 9 || plan.Home.Agent != "Alex" || len(plan.Issues) != 3 {
		t.Fatalf("plan = %+v", plan)
	}
	if code, _, stderr := h.run(t, projectAgent, "documents", "status", "AEP-DESIGN-1"); code == 0 || !strings.Contains(stderr, "not a plan") {
		t.Fatalf("status of a design document = %d, %q", code, stderr)
	}
	other := Scope{AgentID: 7, ProjectID: 2, Label: "test"}
	if code, _, _ := h.run(t, other, "documents", "status", "AEP-PLAN-1"); code != ExitNotFound {
		t.Fatalf("another project's plan = %d, want not found", code)
	}
}

func TestNextStepCoversTheIssueStates(t *testing.T) {
	assigned := func(row ObjectiveIssueStatus) ObjectiveIssueStatus {
		row.Planned, row.Assignee, row.Reviewer = true, "a", "b"
		return row
	}
	running := objectiveapi.Objective{Summary: objectiveapi.Summary{Objective: models.Objective{Key: "AEP-OBJ-1", Orchestration: models.OrchestrationRunning}}}
	paused := running
	paused.Orchestration = models.OrchestrationPaused
	for _, tt := range []struct {
		name      string
		objective objectiveapi.Objective
		row       ObjectiveIssueStatus
		want      string
	}{
		{name: "done", objective: running, row: assigned(ObjectiveIssueStatus{Status: "DONE"})},
		{name: "running", objective: running, row: assigned(ObjectiveIssueStatus{Status: "IN_PROGRESS", Execution: 1, Active: true, Phase: "RUNNING"})},
		{name: "grouped only", objective: running, row: ObjectiveIssueStatus{Key: "AEP-9", Status: "TODO"}, want: "Lead: objective link AEP-OBJ-1 AEP-9"},
		{name: "attempts used up", objective: running, row: assigned(ObjectiveIssueStatus{Status: "IN_PROGRESS", Execution: 1, Phase: "FAILED"}), want: "Owner: attempts used up"},
		{name: "stopped", objective: running, row: assigned(ObjectiveIssueStatus{Status: "IN_PROGRESS", Execution: 1, Phase: "STOPPED", AttemptsLeft: 2}), want: "Lead: read the conversation"},
		{name: "integrated", objective: running, row: assigned(ObjectiveIssueStatus{Status: "IN_REVIEW", Execution: 1, Reviewed: true, Integrated: true}), want: "Owner: accepts it with the objective"},
		{name: "unassigned", objective: running, row: ObjectiveIssueStatus{Status: "TODO", Planned: true}, want: "Lead: assign"},
		{name: "ready", objective: running, row: assigned(ObjectiveIssueStatus{Status: "TODO"}), want: "Antra starts it"},
		{name: "waits for work", objective: running, row: assigned(ObjectiveIssueStatus{Status: "TODO", Waiting: []string{"AEP-2"}}), want: "Waits for AEP-2"},
		{name: "waits for integration", objective: running, row: assigned(ObjectiveIssueStatus{Status: "TODO", Waiting: []string{"AEP-1"}}), want: "Lead: integrate AEP-1"},
		{name: "paused", objective: paused, row: assigned(ObjectiveIssueStatus{Status: "TODO"}), want: "Resume the objective"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := nextStep(tt.row, tt.objective, []string{"AEP-1"})
			if !strings.Contains(got, tt.want) || tt.want == "" && got != "" {
				t.Fatalf("nextStep() = %q, want %q", got, tt.want)
			}
		})
	}
}
