package recovery_test

import (
	"bytes"
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/google/uuid"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// storedExecution returns one issue's record exactly as the database holds it.
func storedExecution(t *testing.T, f *execfixture.Fixture, issueID string) wfmodel.ExecutionCheckpoint {
	t.Helper()
	records, err := f.DB.LoadExecutions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.IssueUID == issueID {
			return record
		}
	}
	t.Fatalf("issue %s has no stored execution", issueID)
	return wfmodel.ExecutionCheckpoint{}
}

// rewrite changes the fixture's database behind the application's back.
func rewrite(t *testing.T, f *execfixture.Fixture, query string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.Dir, "runtime.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	result, err := db.Exec(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		t.Fatalf("changed %d rows: %v", n, err)
	}
}

// One execution whose record cannot be read is set aside. It is left exactly
// as it is and nothing acts on it, while every other execution keeps working.
func TestAnUnreadableExecutionIsSetAsideAlone(t *testing.T) {
	const checkpoint = `UPDATE executions SET checkpoint = json_set(checkpoint, ?, json(?)) WHERE uid = ?`
	for name, damage := range map[string]func(*testing.T, *execfixture.Fixture, string){
		"a field of another type": func(t *testing.T, f *execfixture.Fixture, uid string) {
			rewrite(t, f, checkpoint, "$.view.attempt", `"two"`, uid)
		},
		"another execution's identity": func(t *testing.T, f *execfixture.Fixture, uid string) {
			rewrite(t, f, checkpoint, "$.view.issueId", `"another-issue"`, uid)
		},
		"a phase that contradicts the record": func(t *testing.T, f *execfixture.Fixture, uid string) {
			rewrite(t, f, checkpoint, "$.view.phase", `"ACCEPTED"`, uid)
		},
		"an undecodable run event": func(t *testing.T, f *execfixture.Fixture, _ string) {
			rewrite(t, f, `UPDATE execution_events SET payload = '{"Kind":1}'`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := execfixture.New(t, execfixture.Options{Description: "The file is updated."})
			change := map[string]string{"0/hello.txt": "after\n"}
			work := f.Implement(change)
			work.Events = append(work.Events, agentmock.CommandEvents(f.AssigneeAdapter().Kind(), 1, "go test ./...", true)...)
			f.AssigneeAdapter().Queue(work)
			f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, execfixture.Passed(""), nil))
			f.Start(t)
			before := f.Wait(t, workflowapi.PhaseInReview)
			healthy := f.AddProject(t, "OTHER", nil, map[string]string{"hello.txt": "before\n"})

			original := storedExecution(t, f, f.IssueID)
			damage(t, f, original.UID)
			damaged := storedExecution(t, f, f.IssueID)
			turns := len(f.AssigneeAdapter().Specs()) + len(f.ReviewerAdapter().Specs())

			for range 2 { // the second restart finds the same record and does the same
				f.Restart(t)
				if aside := f.Service.Quarantined(); len(aside) != 1 || aside[0] != f.IssueID {
					t.Fatalf("set aside = %v", aside)
				}
				view := f.View(t)
				if view.Phase != workflowapi.PhaseQuarantined || view.Error != erp.IssueRecordUnreadable.Error() || view.Active ||
					view.IssueKey != before.IssueKey || view.Attempt != original.Attempt {
					t.Fatalf("view = %+v", view)
				}
				listed, err := f.Service.List(ctx)
				if err != nil || len(listed) != 1 || listed[0].Phase != workflowapi.PhaseQuarantined {
					t.Fatalf("list = %+v, %v", listed, err)
				}
			}

			issue, err := f.DB.WorkingIssue(ctx, f.IssueID)
			if err != nil {
				t.Fatal(err)
			}
			for action, run := range map[string]func() error{
				"retry": func() error {
					_, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID, RequestID: uuid.NewString()})
					return err
				},
				"start fresh": func() error {
					_, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID, Fresh: true})
					return err
				},
				"stop":   func() error { _, err := f.Service.Stop(f.IssueID); return err },
				"accept": func() error { _, err := f.Service.Accept(ctx, f.IssueID, ""); return err },
				"accept and deliver": func() error {
					_, err := f.Service.AcceptWithDelivery(ctx, f.IssueID, "", workflowapi.DeliveryChoice{Policy: delivery.KeepIsolated})
					return err
				},
				"comment": func() error {
					_, err := f.Service.Comment(ctx, f.IssueID, uuid.NewString(), "@dev continue")
					return err
				},
				"complete manually": func() error {
					_, err := f.Work.CompleteManually(ctx, f.IssueID, "done elsewhere", issue.Revision)
					return err
				},
			} {
				if got := erp.Public(run()); got != erp.IssueRecordUnreadable {
					t.Errorf("%s = %v", action, got)
				}
			}
			after := storedExecution(t, f, f.IssueID)
			if !bytes.Equal(after.Data, damaged.Data) || after.Version != original.Version || after.Phase != original.Phase {
				t.Fatal("the set-aside record was changed")
			}
			if now, err := f.DB.WorkingIssue(ctx, f.IssueID); err != nil || now.Status != issue.Status || now.Revision != issue.Revision {
				t.Fatalf("the issue was changed: %+v, %v", now, err)
			}
			if ran := len(f.AssigneeAdapter().Specs()) + len(f.ReviewerAdapter().Specs()); ran != turns {
				t.Fatalf("%d turns ran for a set-aside execution", ran-turns)
			}

			// Another project is unaffected.
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, execfixture.Passed(""), nil))
			f.StartIssue(t, healthy.IssueID, false)
			f.WaitIssue(t, healthy.IssueID, workflowapi.PhaseInReview)

			// A start that can read the record restores it as it was.
			if name != "an undecodable run event" {
				rewrite(t, f, `UPDATE executions SET checkpoint = ? WHERE uid = ?`, string(original.Data), original.UID)
				f.Restart(t)
				if view := f.View(t); view.Phase != workflowapi.PhaseInReview || view.ApprovedReview != before.ApprovedReview || len(f.Service.Quarantined()) != 0 {
					t.Fatalf("restored view = %s, approved %q", view.Phase, view.ApprovedReview)
				}
			}
		})
	}
}
