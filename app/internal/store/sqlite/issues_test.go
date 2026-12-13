package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestCriteriaMigrationMergeAndSecondStart(t *testing.T) {
	cases := []struct{ name, description, criteria, want string }{
		{"no description", "", "requirement", "## Acceptance criteria\n\nrequirement"},
		{"unicode whitespace", "Details", "\u00a0\u3000", "Details"},
		{"plain", "Details", "- check one", "Details\n\n## Acceptance criteria\n\n- check one"},
		{"already present", "Details\n- check one", "- check one", "Details\n- check one"},
		{"empty", "Details", "", "Details"},
		{"whitespace", "Details", " \t\n", "Details"},
		{"unicode multiline", "説明", "- 界 🌍\n  detail\n- café\n", "説明\n\n## Acceptance criteria\n\n- 界 🌍\n  detail\n- café\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "migration.sqlite")
			db := buildAt(t, path, 37, map[int]string{34: ""})
			raw, err := json.Marshal(map[string]string{"description": c.description, "criteria": c.criteria})
			if err != nil {
				t.Fatal(err)
			}
			exec(t, db, `INSERT INTO issues(uid,title,description,acceptance_criteria,created_at,updated_at,record) VALUES ('i','Issue',?,?,'now','now',?)`, c.description, c.criteria, string(raw))
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			for start := range 2 {
				upgraded, err := Open(context.Background(), path)
				if err != nil {
					t.Fatal(err)
				}
				var desc, record string
				if err := upgraded.QueryRow(`SELECT description,record FROM issues WHERE uid='i'`).Scan(&desc, &record); err != nil {
					t.Fatal(err)
				}
				var payload map[string]any
				if err := json.Unmarshal([]byte(record), &payload); err != nil {
					t.Fatal(err)
				}
				if desc != c.want || payload["description"] != c.want || payload["criteria"] != nil {
					t.Fatalf("start %d: %q %s", start, desc, record)
				}
				if count(t, upgraded, `SELECT count(*) FROM pragma_table_info('issues') WHERE name='acceptance_criteria'`) != 0 {
					t.Fatal("criteria column remains")
				}
				if err := upgraded.Close(); err != nil {
					t.Fatal(err)
				}
			}
			// Both old import APIs merge the same payload, including exact whitespace.
			var imported workapi.Issue
			if err := json.Unmarshal(raw, &imported); err != nil || imported.Description != c.want {
				t.Fatalf("legacy decode: %+v %v", imported, err)
			}
		})
	}
}

func TestCriteriaMigrationFailureRollsBackAllWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollback.sqlite")
	db := buildAt(t, path, 37, map[int]string{34: ""})
	exec(t, db, `INSERT INTO issues(uid,description,acceptance_criteria,created_at,updated_at,record) VALUES ('i','before','requirements','now','now','{"description":"before","criteria":"requirements"}')`)
	exec(t, db, `INSERT INTO projects(id,name,created_at) VALUES ('p','Project','now')`)
	exec(t, db, `INSERT INTO objectives(id,project_id,title,description,acceptance_criteria,status,wake_budget,created_at,updated_at) VALUES ('o','p','Title','frozen','requirements','ACTIVE',0,'2026-11-01T00:00:00Z','2026-11-01T00:00:00Z')`)
	exec(t, db, `CREATE TRIGGER fail_criteria_migration BEFORE UPDATE ON objectives BEGIN SELECT RAISE(ABORT,'injected migration failure'); END`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if upgraded, err := Open(context.Background(), path); err == nil {
		upgraded.Close()
		t.Fatal("fault did not fail migration")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var desc, criteria, record string
	if err := db.QueryRow(`SELECT description,acceptance_criteria,record FROM issues`).Scan(&desc, &criteria, &record); err != nil {
		t.Fatal(err)
	}
	if desc != "before" || criteria != "requirements" || record != `{"description":"before","criteria":"requirements"}` || count(t, db, `SELECT count(*) FROM schema_migrations WHERE version=38`) != 0 {
		t.Fatalf("partial migration: %q %q %s", desc, criteria, record)
	}
	exec(t, db, `DROP TRIGGER fail_criteria_migration`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := upgraded.Close(); err != nil {
		t.Fatal(err)
	}
}

func (f *deliveryFixture) issue() workapi.Issue {
	f.t.Helper()
	issue, err := f.db.WorkingIssue(f.ctx, issueUID)
	if err != nil {
		f.t.Fatal(err)
	}
	return issue
}

func (f *deliveryFixture) completeManually(reason string) error {
	f.t.Helper()
	return f.db.CompleteIssueManually(f.ctx, issueUID, f.issue().Revision, reason)
}

// withoutTimes drops the timestamps so a history compares by content; each
// entry must still have one.
func withoutTimes(t *testing.T, history []workapi.StatusChange) []workapi.StatusChange {
	t.Helper()
	out := make([]workapi.StatusChange, len(history))
	for i, change := range history {
		if change.At == "" {
			t.Fatalf("status change %d has no time: %+v", i, change)
		}
		change.At = ""
		out[i] = change
	}
	return out
}

// The AEP-28 case: an accepted execution whose delivery did not complete. The
// Director's override moves the issue to Done and leaves the execution and the
// delivery as recorded; a delivery that completes later does not move it again.
func TestManualDoneOverridesAnIncompleteDeliveryAndKeepsItsRecords(t *testing.T) {
	f := newDeliveryFixture(t)
	group := f.accept(f.plan(delivery.LocalCommits, 1))
	first, second := group.Repositories[0], group.Repositories[1]
	blocked := store.Fields{
		Recovery: &deliveryapi.Recovery{Class: delivery.RecoveryRetryable, Reason: "pull request closed"},
	}
	if _, err := f.change(first.UID, delivery.Pending, delivery.Failed, blocked); err != nil {
		t.Fatal(err)
	}
	before, err := f.db.DeliveryGroup(f.ctx, group.UID)
	if err != nil {
		t.Fatal(err)
	}
	if before.Status == delivery.GroupCompleted || f.issueStatus() != workmodel.InReview {
		t.Fatalf("setup: group %s, issue %s", before.Status, f.issueStatus())
	}

	if err := f.completeManually(""); err != nil {
		t.Fatal(err)
	}
	if got := f.issueStatus(); got != workmodel.Done {
		t.Fatalf("issue = %s, want DONE", got)
	}
	after, err := f.db.DeliveryGroup(f.ctx, group.UID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("the override changed the delivery:\n%+v\n%+v", before, after)
	}
	if saved, err := f.db.LoadExecutions(f.ctx); err != nil || len(saved) != 1 || saved[0].Phase != "ACCEPTED" {
		t.Fatalf("execution = %+v, %v", saved, err)
	}
	want := []workapi.StatusChange{
		{From: workmodel.Todo, To: workmodel.InProgress, Actor: workapi.ActorRuntime},
		{From: workmodel.InProgress, To: workmodel.InReview, Actor: workapi.ActorRuntime},
		{From: workmodel.InReview, To: workmodel.Done, Actor: workapi.ActorDirector, Override: true},
	}
	issue := f.issue()
	if got := withoutTimes(t, issue.History); !reflect.DeepEqual(got, want) {
		t.Fatalf("history = %+v\nwant %+v", got, want)
	}
	if len(issue.Completions) != 1 || issue.Completions[0].Reason != "" {
		t.Fatalf("completions = %+v", issue.Completions)
	}

	// The delivery is retried and completes: its record says so, the issue
	// stays Done and gains no second entry.
	for _, step := range [][3]any{
		{first.UID, delivery.Failed, delivery.Pending}, {first.UID, delivery.Pending, delivery.Completed},
		{second.UID, delivery.Pending, delivery.Completed},
	} {
		if _, err := f.change(step[0].(string), step[1].(delivery.RepositoryStatus), step[2].(delivery.RepositoryStatus), store.Fields{}); err != nil {
			t.Fatal(err)
		}
	}
	if done, err := f.db.DeliveryGroup(f.ctx, group.UID); err != nil || done.Status != delivery.GroupCompleted {
		t.Fatalf("group = %+v, %v", done, err)
	}
	if got := f.issue(); got.Status != workmodel.Done || len(got.History) != len(want) {
		t.Fatalf("after the delivery completed: %s %+v", got.Status, got.History)
	}
}

// A result in review can be moved to Done without accepting it. The execution
// keeps its phase; its later checkpoints, as when an acceptance is retried, no
// longer move a Done issue.
func TestManualDoneOfAResultInReviewKeepsTheExecutionPhase(t *testing.T) {
	f := newDeliveryFixture(t)
	const reason = "Verified by hand"
	if err := f.completeManually(reason); err != nil {
		t.Fatal(err)
	}
	if saved, err := f.db.LoadExecutions(f.ctx); err != nil || len(saved) != 1 || saved[0].Phase != "IN_REVIEW" {
		t.Fatalf("execution = %+v, %v", saved, err)
	}
	for _, phase := range []string{"ACCEPTING", "IN_REVIEW", "STOPPED"} {
		f.checkpoint(phase, 1)
		if got := f.issueStatus(); got != workmodel.Done {
			t.Fatalf("checkpoint %s moved the issue to %s", phase, got)
		}
	}
	history := f.issue().History
	last := history[len(history)-1]
	if len(history) != 3 || last.From != workmodel.InReview || last.To != workmodel.Done || !last.Override || last.Reason != reason || last.Actor != workapi.ActorDirector {
		t.Fatalf("history = %+v", history)
	}
	// Reopening is the Director's and is recorded as such.
	reopened := f.issue()
	reopened.Status = workmodel.Todo
	if err := f.db.SaveWorkingIssue(f.ctx, reopened); err != nil {
		t.Fatal(err)
	}
	history = f.issue().History
	if last := history[len(history)-1]; last.From != workmodel.Done || last.To != workmodel.Todo || last.Override || last.Actor != workapi.ActorDirector {
		t.Fatalf("reopen = %+v", last)
	}
}

func TestManualDoneIsRefusedWhileATurnRunsOrWhenAlreadyDone(t *testing.T) {
	f := newDeliveryFixture(t)
	f.checkpoint("REVISING", 1)
	if err := f.completeManually(""); !errors.Is(err, store.ErrStale) {
		t.Fatalf("override during a running turn: %v", err)
	}
	if got := f.issueStatus(); got != workmodel.InProgress {
		t.Fatalf("refusal changed the issue: %s", got)
	}
	f.checkpoint("FAILED", 1)
	if err := f.db.CompleteIssueManually(f.ctx, issueUID, f.issue().Revision-1, ""); !errors.Is(err, store.ErrStale) {
		t.Fatalf("stale revision: %v", err)
	}
	if err := f.completeManually(""); err != nil {
		t.Fatal(err)
	}
	if err := f.completeManually(""); !errors.Is(err, store.ErrStale) {
		t.Fatalf("second override: %v", err)
	}
}

// Older rows name the Director for every change, including the runtime's.
func TestStatusHistoryAttributesRuntimeOnlyChangesOfOlderRows(t *testing.T) {
	rows := `[
		{"kind":"STATUS_CHANGED","actor":"Director","summary":"TODO -> IN_PROGRESS","at":"t1"},
		{"kind":"STATUS_CHANGED","actor":"Director","summary":"IN_PROGRESS -> IN_REVIEW","at":"t2"},
		{"kind":"STATUS_CHANGED","actor":"Director","summary":"IN_REVIEW -> DONE","at":"t3"},
		{"kind":"STATUS_CHANGED","actor":"Director","summary":"DONE -> TODO","at":"t4"},
		{"kind":"COMPLETED_MANUALLY","actor":"Director","summary":"shipped elsewhere","at":"t5"},
		{"kind":"STATUS_CHANGED","actor":"Director","summary":"TODO -> DONE","at":"t5"},
		{"kind":"STATUS_CHANGED","actor":"Director","summary":"not a change","at":"t6"}
	]`
	got, err := statusHistory(rows)
	if err != nil {
		t.Fatal(err)
	}
	want := []workapi.StatusChange{
		{From: workmodel.Todo, To: workmodel.InProgress, Actor: workapi.ActorDirector, At: "t1"},
		{From: workmodel.InProgress, To: workmodel.InReview, Actor: workapi.ActorRuntime, At: "t2"},
		{From: workmodel.InReview, To: workmodel.Done, Actor: workapi.ActorRuntime, At: "t3"},
		{From: workmodel.Done, To: workmodel.Todo, Actor: workapi.ActorDirector, At: "t4"},
		{
			From:     workmodel.Todo,
			To:       workmodel.Done,
			Actor:    workapi.ActorDirector,
			At:       "t5",
			Override: true,
			Reason:   "shipped elsewhere",
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("history = %+v\nwant %+v", got, want)
	}
}

// A save keeps the issue's first key, stores an unknown assignee as nobody and
// counts revisions; a repeated comment is recorded once.
func TestSaveWorkingIssueAssignsAgentsAndKeepsTheKey(t *testing.T) {
	ctx := context.Background()
	db := reopenTeam(t, filepath.Join(t.TempDir(), "issues.sqlite"), nil)
	const agent = "00000000-0000-4000-8000-000000000001"
	saveAgent(t, db, agent, "andrew")
	if err := db.SaveWorkingProjects(ctx, []projectapi.Project{{ID: "p", Name: "Project"}}); err != nil {
		t.Fatal(err)
	}
	issue := workapi.Issue{
		ID:              "00000000-0000-4000-8000-000000000002",
		IssueKey:        "PRO",
		Project:         "p",
		Title:           "Title",
		Assignee:        agent,
		Reviewer:        "nobody",
		Priority:        workmodel.NoPriority,
		Status:          workmodel.Todo,
		WorkspacePolicy: workmodel.Isolated,
		CommitPolicy:    workmodel.AllowCommits,
	}
	if err := db.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	saved, err := db.WorkingIssue(ctx, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.IssueKey != "PRO-01" || saved.Assignee != agent || saved.Reviewer != "" || saved.Revision != 1 {
		t.Fatalf("created issue = %+v", saved)
	}
	saved.IssueKey, saved.Title, saved.Assignee = "OTHER-09", "Changed", ""
	if err := db.SaveWorkingIssue(ctx, saved); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveWorkingIssue(ctx, saved); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a save of an old revision: %v", err)
	}
	comment := workapi.Comment{
		ID:   "request-1",
		Body: "please verify",
	}
	first, err := db.AppendIssueComment(ctx, issue.ID, comment)
	if err != nil {
		t.Fatal(err)
	}
	again, err := db.AppendIssueComment(ctx, issue.ID, comment)
	if err != nil || again.At != first.At {
		t.Fatalf("a repeated comment = %+v, %v; first %+v", again, err, first)
	}
	updated, err := db.WorkingIssue(ctx, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.IssueKey != "PRO-01" || updated.Title != "Changed" || updated.Assignee != "" || updated.Revision != 2 ||
		len(updated.Comments) != 1 {
		t.Fatalf("updated issue = %+v", updated)
	}
}
