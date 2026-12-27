package cli_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// TestTheOwnerApprovesClosingAndAcceptingInOneCard runs a request through the
// real store, workflow and objective service: a rejection changes nothing, an
// approval closes the issues and accepts the objective without starting an
// agent, and every record names the Owner, the approval and who asked.
func TestTheOwnerApprovesClosingAndAcceptingInOneCard(t *testing.T) {
	rig := &objectiveRig{}
	f := execfixture.New(t, execfixture.Options{Notify: rig.notify})
	rig.f = f
	ctx := context.Background()
	rig.open(t)
	defer rig.close(t)
	lead := rig.lead(t)
	created, err := lead.CreateObjective(ctx, cli.ObjectiveCreate{Title: "Greeting"})
	if err != nil {
		t.Fatal(err)
	}
	ref, id := created.Objective.Key, created.Objective.ID
	plan, err := lead.CreateDocument(ctx, cli.DocumentWrite{Type: "plan", Objective: ref, Title: "Greeting", Content: "# Greeting\n"})
	if err != nil {
		t.Fatal(err)
	}
	shown, err := rig.objectives.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	approve := objectiveapi.Approve{ObjectiveID: id, Version: shown.Version, Documents: []objectiveapi.DocumentRevision{{DocumentID: plan.Document.ID, Revision: 1}}}
	if _, err := rig.objectives.Approve(ctx, approve, byOwner); err != nil {
		t.Fatal(err)
	}
	// Both are planned but unassigned, so nothing runs before the request.
	first, err := lead.CreateIssue(ctx, cli.CreateRequest{Title: "Schema", Objective: ref})
	if err != nil {
		t.Fatal(err)
	}
	second, err := lead.CreateIssue(ctx, cli.CreateRequest{Title: "API", Objective: ref, DependsOn: []string{first.Issue.Key}})
	if err != nil {
		t.Fatal(err)
	}
	// The dependent could start as soon as the first is done.
	if _, err := lead.AssignIssue(ctx, second.Issue.Key, cli.AssignRequest{Assignee: f.Assignee.Username, Reviewer: f.Reviewer.Username}); err != nil {
		t.Fatal(err)
	}
	request := cli.OwnerRequest{Close: []string{first.Issue.Key, second.Issue.Key}, Accept: []string{ref}, Reason: "delivered with limits"}
	var refused *cli.Error
	if _, err := lead.RequestOwner(ctx, request); !errors.As(err, &refused) || refused.Code != cli.CodeConflict || !strings.Contains(refused.Message, "no delivery report") {
		t.Fatalf("a request without a report = %v", err)
	}
	report := cli.DocumentWrite{
		Type:    "report",
		Title:   "Delivery",
		Content: "# Delivery\n",
		Plan:    plan.Document.Key,
		Verdict: "LIMITATIONS",
		Commits: []documentapi.Commit{{Repository: "primary", SHA: strings.Repeat("a", 40)}},
	}
	if _, err := lead.CreateDocument(ctx, report); err != nil {
		t.Fatal(err)
	}

	action := "decline"
	rig.confirm = func(context.Context, cli.Scope, string, string) (collaborationapi.Confirmation, error) {
		return collaborationapi.Confirmation{ID: "c0ffee", Outcome: collaborationapi.ConfirmationAnswered, Action: action}, nil
	}
	if _, err := lead.RequestOwner(ctx, request); !errors.As(err, &refused) || refused.Code != cli.CodeForbidden {
		t.Fatalf("a rejected request = %v", err)
	}
	if current, err := rig.objectives.Get(ctx, id); err != nil || current.Progress.Done != 0 || current.Acceptance != nil {
		t.Fatalf("after a rejection = %+v, %v", current.Summary, err)
	}

	action = "accept"
	result, err := lead.RequestOwner(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	for _, done := range result.Actions {
		if done.Error != "" {
			t.Fatalf("actions = %+v", result.Actions)
		}
	}
	accepted, err := rig.objectives.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Stage != objectiveapi.StageAccepted || accepted.Progress.Done != 2 || accepted.Acceptance.Actor != models.ActorHuman {
		t.Fatalf("objective = %+v, accepted by %+v", accepted.Summary, accepted.Acceptance)
	}
	const note = "(approval c0ffee), requested by lead: delivered with limits"
	if !strings.Contains(accepted.Acceptance.Metadata.Reason, note) {
		t.Fatalf("acceptance reason = %q", accepted.Acceptance.Metadata.Reason)
	}
	for _, issueID := range []int64{first.Issue.ID, second.Issue.ID} {
		issue, err := f.DB.Issue(ctx, issueID)
		if err != nil {
			t.Fatal(err)
		}
		completions := execfixture.Completions(issue)
		if issue.Status != models.IssueStatusDone || len(completions) != 1 || !strings.Contains(completions[0].Metadata.Reason, note) {
			t.Fatalf("%s = %s, completions %+v", issue.Key, issue.Status, completions)
		}
		if n := executionsOf(t, f, issueID); n != 0 {
			t.Fatalf("%s was started %d times", issue.Key, n)
		}
	}
	if _, err := lead.RequestOwner(ctx, request); !errors.As(err, &refused) || refused.Code != cli.CodeConflict {
		t.Fatalf("the same request again = %v", err)
	}
}
