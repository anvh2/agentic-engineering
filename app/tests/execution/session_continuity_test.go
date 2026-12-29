package execution_test

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestAHarnessUpdateKeepsTheSessionWhenItCanBeRead(t *testing.T) {
	cases := []struct {
		name     string
		from, to string
		keeps    bool
	}{
		{name: "a patch release", from: "2.1.59 (Claude Code)", to: "2.1.60 (Claude Code)", keeps: true},
		{name: "a minor release", from: "2.1.59 (Claude Code)", to: "2.3.0 (Claude Code)", keeps: true},
		{name: "a major release", from: "2.1.59 (Claude Code)", to: "3.0.0 (Claude Code)"},
		{name: "a downgrade", from: "2.1.60 (Claude Code)", to: "2.1.59 (Claude Code)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria})
			f.SetVersion(tc.from)
			f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, limitError))
			f.Start(t)
			f.Wait(t, models.ExecutionPhaseFailed)

			f.SetVersion(tc.to)
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
			f.Start(t)
			f.Wait(t, models.ExecutionPhaseInReview)
			first, second := f.AssigneeAdapter().Specs()[0], f.AssigneeAdapter().Specs()[1]
			if resumed := second.NativeSessionID == first.NewSessionID; resumed != tc.keeps {
				t.Fatalf("resumed %t, want %t: %q after %q", resumed, tc.keeps, second.NativeSessionID, first.NewSessionID)
			}
			if tc.keeps == strings.Contains(second.Prompt, "Objective (from the runtime") {
				t.Fatalf("a new session needs the objective and a resumed one holds it: %s", second.Prompt)
			}
			requireContains(t, second.Prompt, "changed primary: hello.txt")
		})
	}
}

func sessionMissing(session string) agentmock.Response {
	return agentmock.Response{Result: agent.TurnResult{
		NativeError: "Claude turn failed: No conversation found with session ID: " + session,
		ExitCode:    1,
	}}
}

func TestALostNativeSessionIsReplacedOnceWithItsContext(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, limitError))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)

	f.AssigneeAdapter().Queue(sessionMissing("gone"))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	turns := f.AssigneeAdapter().Specs()
	if len(turns) != 3 || view.Attempt != 2 {
		t.Fatalf("%d assignee turns in %d attempts, want the lost session replaced inside the second", len(turns), view.Attempt)
	}
	lost, replaced := turns[1], turns[2]
	if lost.NativeSessionID == "" || replaced.NativeSessionID != "" || replaced.NewSessionID == turns[0].NewSessionID || replaced.Workdir != lost.Workdir {
		t.Fatalf("lost %+v, replaced %+v", lost, replaced)
	}
	requireContains(t, replaced.Prompt, "Objective (from the runtime", testCriteria, "changed primary: hello.txt")
	if notes := strings.Join(f.Contents(t, f.IssueID), "\n"); !strings.Contains(notes, "no longer holds the session") {
		t.Fatalf("the Execution Log does not say the session was replaced: %s", notes)
	}
}

func TestALostSessionIsNotReplacedTwice(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, limitError))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	f.AssigneeAdapter().Queue(sessionMissing("gone"))
	f.AssigneeAdapter().Queue(sessionMissing("also gone"))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	if got := len(f.AssigneeAdapter().Specs()); got != 3 {
		t.Fatalf("native turns = %d, want 3", got)
	}
}
