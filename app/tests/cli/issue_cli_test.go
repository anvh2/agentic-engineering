package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr/testr"
	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

type notifications struct {
	mu  sync.Mutex
	ids []int64
}

func (n *notifications) notify(id int64) {
	n.mu.Lock()
	n.ids = append(n.ids, id)
	n.mu.Unlock()
}

func (n *notifications) count(id int64) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(slices.DeleteFunc(slices.Clone(n.ids), func(v int64) bool { return v != id }))
}

// TestTheCLIDrivesTheRealIssueServices runs the CLI server on the real
// SQLite store, work service and issue workflow service of the desktop.
func TestTheCLIDrivesTheRealIssueServices(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	other := f.AddProject(t, "OTH", nil)
	dir, err := os.MkdirTemp("", "acli")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, cli.SocketName)
	events := &notifications{}
	grants := cli.NewGrants(socket)
	server, err := cli.Listen(socket, grants, cli.Sources{
		Records:  func() (cli.Records, error) { return f.DB, nil },
		Work:     func() (cli.Work, error) { return f.Work, nil },
		Comments: func() (cli.Comments, error) { return f.Service, nil },
		Notify:   events.notify,
	}, testr.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	creds, revoke := grants.Issue(cli.Scope{AgentID: f.Assignee.ID, AgentName: f.Assignee.Username, ProjectID: f.Project, Label: "integration"}, time.Hour)
	defer revoke()
	client := cli.NewClient(creds.Socket, creds.Token)
	ctx := context.Background()

	created, err := client.CreateIssue(ctx, cli.CreateRequest{Title: "Filed by an agent", Description: "Found while testing", Priority: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if created.Issue.Key != "FIX-2" || created.Issue.ProjectID != f.Project || created.Issue.Status != "TODO" {
		t.Fatalf("created = %+v", created.Issue)
	}
	id := created.Issue.ID
	title, status := "Filed and triaged by an agent", "backlog"
	if _, err := client.UpdateIssue(ctx, created.Issue.Key, cli.UpdateRequest{Title: &title, Status: &status, Version: created.Issue.Version}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.UpdateIssue(ctx, created.Issue.Key, cli.UpdateRequest{Title: &title, Version: created.Issue.Version}); code(err) != cli.CodeConflict {
		t.Fatalf("a stale update = %v", err)
	}
	assigned, err := client.AssignIssue(ctx, created.Issue.Key, cli.AssignRequest{Assignee: f.Reviewer.Username})
	if err != nil {
		t.Fatal(err)
	}
	if assigned.Issue.Assignee == nil || assigned.Issue.Assignee.ID != f.Reviewer.ID {
		t.Fatalf("assignee = %+v", assigned.Issue.Assignee)
	}
	commented, err := client.CommentIssue(ctx, created.Issue.Key, cli.CommentRequest{Body: "Reproduced on main."})
	if err != nil {
		t.Fatal(err)
	}
	if commented.Comment.Actor != string(models.ActorRuntime) || commented.Disposition != "recorded" {
		t.Fatalf("comment = %+v", commented)
	}
	got, err := client.GetIssue(ctx, strconv.FormatInt(id, 10))
	if err != nil {
		t.Fatal(err)
	}
	if got.Issue.Title != title || got.Issue.Status != "BACKLOG" || got.Issue.Priority != "HIGH" || len(got.Issue.Comments) != 1 {
		t.Fatalf("get = %+v", got.Issue)
	}

	stored, err := f.DB.Issue(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Title != title || stored.Status != models.IssueStatusBacklog || stored.AssigneeID == nil || *stored.AssigneeID != f.Reviewer.ID || stored.Version != 3 {
		t.Fatalf("stored = %+v", stored.Issue)
	}
	if len(stored.Comments) != 1 || stored.Comments[0].Actor != models.ActorRuntime || stored.Comments[0].Content != "Reproduced on main." {
		t.Fatalf("stored comments = %+v", stored.Comments)
	}
	if len(stored.Activities) != 3 {
		t.Fatalf("stored activities = %+v", stored.Activities)
	}
	for _, activity := range stored.Activities {
		if activity.Actor != models.ActorRuntime {
			t.Fatalf("activity %s was attributed to %s", activity.Kind, activity.Actor)
		}
	}
	if n := events.count(id); n != 4 {
		t.Fatalf("the desktop was notified %d times, want 4", n)
	}

	if _, err := client.GetIssue(ctx, "OTH-1"); code(err) != cli.CodeForbidden {
		t.Fatalf("another project's issue = %v", err)
	}
	if _, err := client.CommentIssue(ctx, "OTH-1", cli.CommentRequest{Body: "x"}); code(err) != cli.CodeForbidden {
		t.Fatalf("commenting on another project = %v", err)
	}
	if untouched, err := f.DB.Issue(ctx, other.IssueID); err != nil || len(untouched.Comments) != 0 {
		t.Fatalf("another project's issue changed: %+v, %v", untouched.Comments, err)
	}

	var stdout, stderr bytes.Buffer
	env := creds.Env()
	exit := cli.Main(ctx, []string{"issue", "get", "FIX-2", "--json"}, cli.IO{Stdout: &stdout, Stderr: &stderr, Getenv: func(k string) string { return env[k] }})
	var result cli.IssueResult
	if exit != cli.ExitOK || json.Unmarshal(stdout.Bytes(), &result) != nil || result.Issue.ID != id {
		t.Fatalf("antra issue get: exit %d, %q, %q", exit, stdout.String(), stderr.String())
	}

	desktop, err := f.Work.Save(ctx, models.Issue{ProjectID: f.Project, Title: "Filed by the Director", Priority: models.IssuePriorityLow,
		Status: models.IssueStatusTodo, WorkspacePolicy: models.WorkspacePolicyIsolated, CommitPolicy: models.CommitPolicyNoCommits})
	if err != nil || desktop.Activities[0].Actor != models.ActorHuman {
		t.Fatalf("a desktop issue = %+v, %v", desktop.Activities, err)
	}

	t.Run("agent records verification after acceptance", func(t *testing.T) {
		f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/verification.txt": "verified\n"}))
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed("", "go test ./..."), agentmock.CommandEvents(agent.Kind(f.Harnesses.ReviewerHarness), 1, "go test ./...", true)))
		f.Start(t)
		f.Wait(t, models.ExecutionPhaseInReview)
		f.WaitIdle(t)
		if _, err := f.Service.Accept(ctx, f.IssueID, "verified"); err != nil {
			t.Fatal(err)
		}
		before := f.View(t)
		issueBefore, err := f.DB.Issue(ctx, f.IssueID)
		if err != nil {
			t.Fatal(err)
		}
		messages := f.Conversation(t, f.IssueID, 0)
		key := uuid.NewString()
		req := cli.CommentRequest{Body: "@dev Integration verified", Key: key}
		first, err := client.CommentIssue(ctx, issueBefore.Key, req)
		if err != nil {
			t.Fatal(err)
		}
		again, err := client.CommentIssue(ctx, issueBefore.Key, req)
		if err != nil || !reflect.DeepEqual(first, again) || first.Status != "DONE" || first.Disposition != "recorded" {
			t.Fatalf("replay: %+v %+v %v", first, again, err)
		}
		req.Body = "different"
		if _, err := client.CommentIssue(ctx, issueBefore.Key, req); code(err) != cli.CodeConflict {
			t.Fatalf("changed body: %v", err)
		}
		if _, err := f.Service.Comment(ctx, f.IssueID, uuid.NewString(), "Director comment"); !errors.Is(err, erp.CommentNeedsReopen) {
			t.Fatalf("Director comment: %v", err)
		}
		if _, err := f.Service.LeadMessage(ctx, f.IssueID, "lead", "", uuid.NewString(), "message"); !errors.Is(err, erp.CommentNeedsReopen) {
			t.Fatalf("Lead message: %v", err)
		}
		stored, err := f.DB.Issue(ctx, f.IssueID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(stored.Issue, issueBefore.Issue) || len(stored.Comments) != len(issueBefore.Comments)+1 || len(stored.Activities) != len(issueBefore.Activities)+1 {
			t.Fatalf("issue changed unexpectedly: %+v", stored)
		}
		if !reflect.DeepEqual(before, f.View(t)) || !reflect.DeepEqual(messages, f.Conversation(t, f.IssueID, 0)) {
			t.Fatal("execution or conversation changed")
		}
		stdout.Reset()
		stderr.Reset()
		exit := cli.Main(ctx, []string{"issue", "comment", issueBefore.Key, "--body", "@dev Integration verified", "--key", key}, cli.IO{Stdout: &stdout, Stderr: &stderr, Getenv: func(k string) string { return env[k] }})
		if exit != cli.ExitOK || !strings.Contains(stdout.String(), "issue stays Done") {
			t.Fatalf("plain output: %d %q %q", exit, stdout.String(), stderr.String())
		}
	})

}

func code(err error) string {
	var public *cli.Error
	if errors.As(err, &public) {
		return public.Code
	}
	return ""
}

// TestALeadAssignsAnAssigneeAndAReviewer checks that an issue filed through
// the CLI can be made startable through the CLI: an execution needs an
// assignee and a different reviewer.
func TestALeadAssignsAnAssigneeAndAReviewer(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	dir, err := os.MkdirTemp("", "acli")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, cli.SocketName)
	grants := cli.NewGrants(socket)
	server, err := cli.Listen(socket, grants, cli.Sources{
		Records:  func() (cli.Records, error) { return f.DB, nil },
		Work:     func() (cli.Work, error) { return f.Work, nil },
		Comments: func() (cli.Comments, error) { return f.Service, nil },
		Notify:   (&notifications{}).notify,
	}, testr.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	creds, revoke := grants.Issue(cli.Scope{AgentID: f.Assignee.ID, AgentName: f.Assignee.Username, ProjectID: f.Project, Label: "lead"}, time.Hour)
	defer revoke()
	client := cli.NewClient(creds.Socket, creds.Token)
	ctx := context.Background()

	created, err := client.CreateIssue(ctx, cli.CreateRequest{Title: "Fix the flaky import test"})
	if err != nil {
		t.Fatal(err)
	}
	assigned, err := client.AssignIssue(ctx, created.Issue.Key, cli.AssignRequest{Assignee: f.Assignee.Username, Reviewer: f.Reviewer.Username})
	if err != nil {
		t.Fatal(err)
	}
	if assigned.Issue.Assignee == nil || assigned.Issue.Assignee.ID != f.Assignee.ID || assigned.Issue.Reviewer == nil || assigned.Issue.Reviewer.ID != f.Reviewer.ID {
		t.Fatalf("assigned = %+v / %+v", assigned.Issue.Assignee, assigned.Issue.Reviewer)
	}
	if _, err := client.AssignIssue(ctx, created.Issue.Key, cli.AssignRequest{Reviewer: f.Assignee.Username}); err == nil {
		t.Fatal("the assignee was accepted as its own reviewer")
	}
	kept, err := client.AssignIssue(ctx, created.Issue.Key, cli.AssignRequest{Reviewer: "none"})
	if err != nil {
		t.Fatal(err)
	}
	if kept.Issue.Assignee == nil || kept.Issue.Assignee.ID != f.Assignee.ID || kept.Issue.Reviewer != nil {
		t.Fatalf("after removing the reviewer: %+v / %+v", kept.Issue.Assignee, kept.Issue.Reviewer)
	}
	stored, err := f.DB.Issue(ctx, created.Issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.AssigneeID == nil || *stored.AssigneeID != f.Assignee.ID || stored.ReviewerID != nil {
		t.Fatalf("stored = %+v", stored.Issue)
	}
}
