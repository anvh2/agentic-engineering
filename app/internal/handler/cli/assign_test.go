package cli

import (
	"context"
	"strings"
	"testing"

	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestAssignResolvesActiveAgents(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	client := h.client(t, projectAgent)
	assigned, err := client.AssignIssue(ctx, "AEP-1", AssignRequest{Assignee: "@rev"})
	if err != nil || assigned.Issue.Assignee == nil || assigned.Issue.Assignee.ID != 8 {
		t.Fatalf("by username = %+v, %v", assigned.Issue.Assignee, err)
	}
	if assigned, err := client.AssignIssue(ctx, "AEP-1", AssignRequest{Assignee: "7"}); err != nil || assigned.Issue.Assignee.Username != "dev" {
		t.Fatalf("by id = %+v, %v", assigned.Issue.Assignee, err)
	}
	if assigned, err := client.AssignIssue(ctx, "AEP-1", AssignRequest{Assignee: "none"}); err != nil || assigned.Issue.Assignee != nil {
		t.Fatalf("unassign = %+v, %v", assigned.Issue.Assignee, err)
	}
	if _, err := client.AssignIssue(ctx, "AEP-1", AssignRequest{Assignee: "Dev Agent"}); code(err) != CodeInvalid {
		t.Fatalf("ambiguous name = %v", err)
	}
	if _, err := client.AssignIssue(ctx, "AEP-1", AssignRequest{Assignee: "old"}); code(err) != CodeNotFound {
		t.Fatalf("inactive agent = %v", err)
	}
	if _, err := client.AssignIssue(ctx, "AEP-1", AssignRequest{Assignee: "rev", Version: 1}); code(err) != CodeConflict {
		t.Fatalf("stale version = %v", err)
	}
	if _, err := client.AssignIssue(ctx, "OTH-2", AssignRequest{Assignee: "rev"}); code(err) != CodeForbidden {
		t.Fatalf("other project = %v", err)
	}
	if notified, actors := h.backend.snapshot(); len(notified) != 3 || actors[0] != models.ActorRuntime {
		t.Fatalf("notified %v, actors %v", notified, actors)
	}
}

func TestMatchAgent(t *testing.T) {
	agents := []teamapi.Agent{
		{Agent: models.Agent{ID: 1, Username: "a", Name: "Alpha"}},
		{Agent: models.Agent{ID: 2, Username: "b", Name: "Alpha"}},
		{Agent: models.Agent{ID: 3, Username: "c", Name: "Gamma"}},
	}
	if id, err := matchAgent(agents, "gamma"); err != nil || id != 3 {
		t.Fatalf("by name = %d, %v", id, err)
	}
	if id, err := matchAgent(agents, "B"); err != nil || id != 2 {
		t.Fatalf("by username = %d, %v", id, err)
	}
	if _, err := matchAgent(agents, "42"); err == nil || err.Code != CodeNotFound {
		t.Fatalf("unknown id = %v", err)
	}
	if _, err := matchAgent(agents, "alpha"); err == nil || err.Code != CodeInvalid {
		t.Fatalf("ambiguous = %v", err)
	}
}

func TestAssignCommand(t *testing.T) {
	h := newHarness(t)
	exit, stdout, _ := h.run(t, projectAgent, "issue", "assign", "AEP-1", "--assignee", "dev")
	if exit != ExitOK || !strings.Contains(stdout, "Assigned AEP-1 to dev") {
		t.Fatalf("assign: %d %q", exit, stdout)
	}
	if exit, _, _ := h.run(t, projectAgent, "issue", "assign", "AEP-1", "--assignee", "nobody"); exit != ExitNotFound {
		t.Fatalf("unknown agent exit = %d", exit)
	}
}
