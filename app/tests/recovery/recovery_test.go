package recovery_test

import (
	"context"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestRestoreInterruptsAnInFlightExecutionAndRetainsWorkspaceReferences(t *testing.T) {
	seed, point := crashApplication(t, models.HarnessClaude)
	options, _ := crashAppOptions(models.HarnessClaude)
	f := execfixture.Open(t, seed, options)

	view := f.View(t)
	if view.Phase != models.ExecutionPhaseInterrupted || view.Active || view.Attempt != 1 {
		t.Fatalf("unexpected recovered state: %s/%t/%d", view.Phase, view.Active, view.Attempt)
	}
	if len(view.Repositories) == 0 || view.Repositories[0].AssigneeDir != point.Workdir {
		t.Fatalf("workspace reference changed: %+v, want %s", view.Repositories, point.Workdir)
	}

	rows, err := f.DB.IssueExecutions(context.Background(), f.IssueID)
	if err != nil || len(rows) != 1 || rows[0].Phase != models.ExecutionPhaseInterrupted {
		t.Fatalf("unexpected persisted recovery state: %+v, %v", rows, err)
	}

	f.Restart(t)
	again := f.View(t)
	if again.Phase != models.ExecutionPhaseInterrupted || len(again.Repositories) == 0 || again.Repositories[0].AssigneeDir != point.Workdir {
		t.Fatalf("a second restart changed the recovered execution: %+v", again.Repositories)
	}
}
