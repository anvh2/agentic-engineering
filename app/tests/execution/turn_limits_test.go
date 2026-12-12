package execution_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// failures are the native events of a command that fails the same way n times.
func failures(n int) []agent.Event {
	var events []agent.Event
	for i := range n {
		pair := agentmock.CommandEvents(agent.Claude, 2*i+1, "golangci-lint run ./...", false)
		pair[1].Raw = []byte(strings.Replace(string(pair[1].Raw), "Exit code 1", `Exit code 127\ngolangci-lint: command not found`, 1))
		events = append(events, pair...)
	}
	return events
}

// A turn that passes a limit is stopped once, keeps its partial work, loses its
// credential, and waits for the Director, who can continue it.
func TestATurnThatPassesALimitWaitsForTheDirector(t *testing.T) {
	for name, test := range map[string]struct {
		limits workflow.TurnLimits
		events []agent.Event
		want   erp.Code
	}{
		"turn time":        {limits: workflow.TurnLimits{Duration: 2 * time.Second}, want: erp.TurnTimeReached},
		"silence":          {limits: workflow.TurnLimits{Silence: 2 * time.Second}, want: erp.TurnSilent},
		"repeated failure": {events: failures(3), want: erp.TurnFailureRepeated},
		"tool calls": {
			limits: workflow.TurnLimits{ToolCalls: 2},
			events: failures(2 + 1)[:5],
			want:   erp.TurnToolCallsReached,
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria, MCP: true, Limits: test.limits})
			hang := f.Hang(map[string]string{"0/partial.txt": "partial\n"}, make(chan agent.TurnSpec, 1))
			// The work is on disk before the harness reports what it ran.
			hang.Observe = func(_ context.Context, spec agent.TurnSpec) ([]agent.Event, error) {
				return test.events, execfixture.WriteFiles(spec, map[string]string{"0/partial.txt": "partial\n"})
			}
			f.AssigneeAdapter().Queue(hang)
			f.Start(t)
			view := f.Wait(t, workflowapi.PhaseFailed)

			if view.Error != test.want.Error() {
				t.Fatalf("error = %q, want %q", view.Error, test.want.Error())
			}
			if view.Cause != workflowapi.CauseLimit {
				t.Fatalf("cause = %q, want %q", view.Cause, workflowapi.CauseLimit)
			}
			specs := f.AssigneeAdapter().Specs()
			if len(specs) != 1 || len(view.Runs) != 1 || view.Runs[0].State != "INTERRUPTED" {
				t.Fatalf("turns = %d, runs = %+v; want one interrupted turn and no automatic retry", len(specs), view.Runs)
			}
			if !slices.ContainsFunc(view.Repositories, func(r workflowapi.RepositoryState) bool { return len(r.Files) > 0 }) {
				t.Fatalf("partial work was not captured: %+v", view.Repositories)
			}
			if data, err := os.ReadFile(filepath.Join(specs[0].Workdir, "partial.txt")); err != nil || string(data) != "partial\n" {
				t.Fatalf("partial work on disk = %q, %v", data, err)
			}
			err := f.WithCollaborator(t.Context(), specs[0], func(c execfixture.Collaborator) error {
				_, err := c.Objective(t.Context())
				return err
			})
			if err == nil {
				t.Fatal("the stopped turn's credential still works")
			}

			f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/done.txt": "done\n"}))
			f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, execfixture.Passed("", ""), nil))
			f.Start(t)
			f.Wait(t, workflowapi.PhaseInReview)
		})
	}
}

// A Stop that arrives first stays the Director's Stop.
func TestAStoppedTurnIsNotReportedAsALimit(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, Limits: workflow.TurnLimits{Duration: time.Minute}})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(nil, started))
	f.Start(t)
	<-started
	if _, err := f.Service.Stop(f.IssueID); err != nil && !errors.Is(err, erp.IssueRunning) {
		t.Fatal(err)
	}
	if view := f.Wait(t, workflowapi.PhaseStopped); view.Error != "" {
		t.Fatalf("error = %q", view.Error)
	}
}
