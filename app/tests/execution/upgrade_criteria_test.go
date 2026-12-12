package execution_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	issues "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// A real checkpoint and captured worktrees are put back into the pre-removal
// schema, then opened by the upgraded application. No native inference runs.
func TestCriteriaUpgradeContinuesFrozenExecution(t *testing.T) {
	for _, phase := range []issues.Phase{
		issues.PhasePreparing,
		issues.PhaseImplementing,
		issues.PhaseReviewing,
		issues.PhaseRevising,
		issues.PhaseResponding,
		issues.PhaseStopping,
		issues.PhaseAccepting,
		issues.PhaseInReview,
		issues.PhaseFailed,
		issues.PhaseStopped,
		issues.PhaseInterrupted,
	} {
		t.Run(string(phase), func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: "Frozen description"})
			f.AssigneeAdapter().Queue(f.Implement(change))
			const verification = "go test ./unmatched passed\n界"
			f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification, nil))
			f.Start(t)
			before := f.Wait(t, issues.PhaseInReview)
			f.Close(t)
			db, err := sql.Open("sqlite", filepath.Join(f.Dir, "runtime.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			execute := func(query string, args ...any) {
				t.Helper()
				if _, err := db.Exec(query, args...); err != nil {
					t.Fatal(err)
				}
			}
			execute(`ALTER TABLE issues ADD COLUMN acceptance_criteria TEXT NOT NULL DEFAULT ''`)
			execute(`ALTER TABLE objectives ADD COLUMN acceptance_criteria TEXT NOT NULL DEFAULT ''`)
			const criteria = "- 保持 🌍\n  multiline text\n- review independently\n"
			execute(`UPDATE issues SET acceptance_criteria=?, record=json_set(record,'$.criteria',?)`, criteria, criteria)
			// Exercise fallback to frozen request even when the objective column is empty.
			execute(`UPDATE objectives SET acceptance_criteria='' WHERE id=?`, before.ObjectiveID)
			if phase == issues.PhaseInReview {
				execute(`UPDATE issues SET acceptance_criteria='Edited requirement',record=json_set(record,'$.criteria','Edited requirement')`)
			}
			execute(`UPDATE executions SET phase=?, checkpoint=json_set(checkpoint,'$.request.acceptanceCriteria',?,'$.view.phase',?)`, phase, criteria, phase)
			attemptStatus := "IN_PROGRESS"
			switch phase {
			case issues.PhaseInReview, issues.PhaseFailed, issues.PhaseStopped, issues.PhaseInterrupted:
				attemptStatus = string(phase)
			}
			execute(`UPDATE execution_attempts SET status=?`, attemptStatus)
			if phase != issues.PhaseInReview {
				execute(`UPDATE issues SET status='IN_PROGRESS',record=json_set(record,'$.status','IN_PROGRESS')`)
			}
			execute(`UPDATE executions SET checkpoint=json_remove(json_set(checkpoint,'$.assignee.checkouts',json_extract(checkpoint,'$.checkouts')),'$.checkouts')`)
			for _, statement := range execfixture.BeforeTaskRemoval {
				execute(statement)
			}
			execute(`DELETE FROM schema_migrations WHERE version>=38`)
			var oldCheckpoint string
			if err := db.QueryRow(`SELECT checkpoint FROM executions`).Scan(&oldCheckpoint); err != nil {
				t.Fatal(err)
			}
			var checkpoint map[string]any
			if err := json.Unmarshal([]byte(oldCheckpoint), &checkpoint); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			f.Restart(t)
			recovered := f.View(t)
			if !reflect.DeepEqual(recovered.Reviews, before.Reviews) || !reflect.DeepEqual(recovered.Commands, before.Commands) || !reflect.DeepEqual(recovered.Messages, before.Messages) {
				t.Fatal("review, message or observed command history changed")
			}
			var raw string
			db, err = sql.Open("sqlite", filepath.Join(f.Dir, "runtime.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT checkpoint FROM executions`).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(raw), &checkpoint); err != nil {
				t.Fatal(err)
			}
			request := checkpoint["request"].(map[string]any)
			want := "Frozen description\n\n## Acceptance criteria\n\n" + criteria
			if request["description"] != want || request["acceptanceCriteria"] != nil {
				t.Fatalf("request: %+v", request)
			}
			objective, err := f.DB.FindObjective(context.Background(), before.ObjectiveID)
			if err != nil || objective.Description != want {
				t.Fatalf("objective: %+v %v", objective, err)
			}
			if recovered.Phase != issues.PhaseInReview {
				f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, "Inspected after upgrade", nil))
				f.Start(t)
				f.Wait(t, issues.PhaseInReview)
			}
			reviews, err := f.DB.ListReviews(context.Background(), before.ObjectiveID)
			if err != nil || len(reviews) == 0 || reviews[0].Verification != verification {
				t.Fatalf("review history changed: %+v %v", reviews, err)
			}
			if _, err := f.Service.Accept(context.Background(), f.IssueID, "accepted upgraded execution"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
