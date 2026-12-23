package execution_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const openFinding = "hello.txt drops the trailing newline."

// requestChanges leaves the execution in a revision that the assignee has not
// finished: the reviewer's request is open and the revising turn is running.
func requestChanges(t *testing.T, f *execfixture.Fixture) {
	t.Helper()
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, openFinding, failingTests(agent.Codex)))
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "half fixed\n"}, started))
	f.Start(t)
	<-started
}

func TestOpenFindingsSurviveAnInterruptedRevision(t *testing.T) {
	cases := []struct {
		name      string
		interrupt func(*testing.T, *execfixture.Fixture)
	}{
		{name: "restart", interrupt: func(t *testing.T, f *execfixture.Fixture) { f.Restart(t) }},
		{name: "stop", interrupt: func(t *testing.T, f *execfixture.Fixture) {
			if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
				t.Fatal(err)
			}
			f.Wait(t, models.ExecutionPhaseStopped)
		}},
		{name: "restart, then stop", interrupt: func(t *testing.T, f *execfixture.Fixture) {
			f.Restart(t)
			if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria})
			requestChanges(t, f)
			tc.interrupt(t, f)
			reviewed := f.View(t).Repositories[0].Checkout.SnapshotCommit

			f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "fixed\n"}))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
			f.Start(t)
			view := f.Wait(t, models.ExecutionPhaseInReview)

			turns := f.AssigneeAdapter().Specs()
			if revision := turns[len(turns)-1].Prompt; !strings.Contains(revision, openFinding) || !strings.Contains(revision, "The independent reviewer requested changes") {
				t.Fatalf("the open request for changes is lost: %s", revision)
			}
			reviews := f.ReviewerAdapter().Specs()
			second := reviews[len(reviews)-1].Prompt
			if len(reviews) != 2 || !strings.Contains(second, "since the previous review run") {
				t.Fatalf("the second review does not know what changed since the first: %s", second)
			}
			if final := view.Repositories[0].Checkout.SnapshotCommit; final == reviewed || !strings.Contains(second, final) {
				t.Fatalf("the second review names another snapshot than %s: %s", final, second)
			}
		})
	}
}

func TestTheAssigneeReadsEveryFindingInFull(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	long := func(name string) string {
		var text strings.Builder
		for i := 1; text.Len() < collaborationapi.MaxSummaryBytes-80; i++ {
			fmt.Fprintf(&text, "%s %d: file_%d.go keeps a stale value.\n", name, i, i)
		}
		return text.String() + name + " last: the final one blocks."
	}
	findings, checks := long("Finding"), long("Check")
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(agentmock.Response{Do: func(ctx context.Context, spec agent.TurnSpec) error {
		return f.WithCollaborator(ctx, spec, func(c execfixture.Collaborator) error {
			return c.Review(ctx, models.ReviewVerdictChangesRequested, findings, checks)
		})
	}})
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "fixed\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	revision := f.AssigneeAdapter().Specs()[1].Prompt
	for _, want := range []string{findings, checks} {
		if !strings.Contains(revision, want) {
			t.Fatalf("a finding was cut from the revision (%d bytes of prompt): %s", len(revision), revision)
		}
	}
}
