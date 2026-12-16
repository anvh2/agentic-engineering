package cli

import (
	"testing"

	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestEnumsAcceptFriendlySpellings(t *testing.T) {
	for _, in := range []string{"in-progress", "In Progress", " IN_PROGRESS "} {
		if got, err := parseStatus(in); err != nil || got != models.IssueStatusInProgress {
			t.Errorf("parseStatus(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := parseStatus("later"); err == nil || err.Code != CodeInvalid {
		t.Fatalf("unknown status = %v", err)
	}
	if got, err := parsePriority("no-priority"); err != nil || got != models.IssuePriorityNoPriority {
		t.Fatalf("parsePriority = %q, %v", got, err)
	}
	if _, err := parsePriority("now"); err == nil {
		t.Fatal("unknown priority accepted")
	}
}

func TestFindIssueResolvesIdsAndKeysWithinTheGrant(t *testing.T) {
	issues := []workapi.Issue{
		{Issue: models.Issue{ID: 1, Key: "AEP-1", ProjectID: 1}},
		{Issue: models.Issue{ID: 2, Key: "OTH-2", ProjectID: 2}},
	}
	project := Scope{ProjectID: 1}
	if got, err := findIssue(issues, "aep-1", project); err != nil || got.ID != 1 {
		t.Fatalf("by key = %+v, %v", got, err)
	}
	if got, err := findIssue(issues, "1", project); err != nil || got.Key != "AEP-1" {
		t.Fatalf("by id = %+v, %v", got, err)
	}
	if _, err := findIssue(issues, "OTH-2", project); err == nil || err.Code != CodeForbidden {
		t.Fatalf("other project = %v", err)
	}
	if got, err := findIssue(issues, "2", Scope{}); err != nil || got.ID != 2 {
		t.Fatalf("all-projects grant = %+v, %v", got, err)
	}
	if _, err := findIssue(issues, "AEP-9", project); err == nil || err.Code != CodeNotFound {
		t.Fatalf("missing = %v", err)
	}
	if _, err := findIssue(issues, " ", project); err == nil || err.Code != CodeInvalid {
		t.Fatalf("blank = %v", err)
	}
}

func TestRenderNamesAgentsAndOptionallyComments(t *testing.T) {
	assignee, ghost := int64(7), int64(99)
	key := "k"
	issue := workapi.Issue{
		Issue:    models.Issue{ID: 1, Key: "AEP-1", AssigneeID: &assignee, ReviewerID: &ghost, Status: models.IssueStatusTodo},
		Comments: []models.IssueComment{{ID: 3, Key: &key, Actor: models.ActorRuntime, Content: "hi"}},
	}
	agents := []teamapi.Agent{{Agent: models.Agent{ID: 7, Username: "dev", Name: "Dev"}}}
	out := render(issue, agents, true)
	if out.Assignee == nil || out.Assignee.Username != "dev" || out.Reviewer == nil || out.Reviewer.ID != 99 || out.Reviewer.Username != "" {
		t.Fatalf("agents = %+v %+v", out.Assignee, out.Reviewer)
	}
	if len(out.Comments) != 1 || out.Comments[0].Actor != "RUNTIME" || out.Comments[0].Body != "hi" {
		t.Fatalf("comments = %+v", out.Comments)
	}
	if render(issue, agents, false).Comments != nil {
		t.Fatal("a list view carries comments")
	}
}
