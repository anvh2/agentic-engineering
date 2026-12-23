package execution_test

import (
	"context"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const (
	changedDescription = "Both files are updated.\nThe greeting is in French.\nThe test command passes."
	changedNote        = "The Director changed the objective"
)

func editDescription(t *testing.T, f *execfixture.Fixture, description string) {
	t.Helper()
	issue, err := f.DB.Issue(context.Background(), f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	issue.Description = description
	if _, err := f.Work.Save(context.Background(), issue.Issue); err != nil {
		t.Fatal(err)
	}
}

func TestRetryAppliesAnEditedObjectiveToTheWorkInProgress(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, "tool crashed"))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)

	editDescription(t, f, changedDescription)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, "Not French.", failingTests(agent.Codex)))
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "bonjour\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	turns := f.AssigneeAdapter().Specs()
	if len(turns) != 3 || turns[1].Workdir != turns[0].Workdir || turns[1].NativeSessionID == "" {
		t.Fatalf("the retry left the worktree or the session: %d turns, %+v", len(turns), turns[1])
	}
	if !strings.Contains(turns[1].Prompt, changedNote) || !strings.Contains(turns[1].Prompt, "The greeting is in French.") {
		t.Fatalf("the resumed session was not given the new objective: %s", turns[1].Prompt)
	}
	if strings.Contains(turns[2].Prompt, changedNote) {
		t.Fatalf("the change was announced twice: %s", turns[2].Prompt)
	}
	review := f.ReviewerAdapter().Specs()[0].Prompt
	if !strings.Contains(review, "The greeting is in French.") || strings.Contains(review, changedNote) {
		t.Fatalf("a first review reads the current objective only: %s", review)
	}
	if view.Metadata.Request.Description != changedDescription || len(view.Metadata.ObjectiveChangedFor) != 0 {
		t.Fatalf("recorded objective %q, still pending for %v", view.Metadata.Request.Description, view.Metadata.ObjectiveChangedFor)
	}
}

func TestAnEditedObjectiveReturnsASubmissionToTheAssignee(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(partialTurn(nil, limitError))
	f.Start(t)
	if view := f.Wait(t, models.ExecutionPhaseFailed); !view.Metadata.Submitted {
		t.Fatalf("setup: %+v", view.Metadata)
	}

	editDescription(t, f, changedDescription)
	f.AssigneeAdapter().Queue(partialTurn(nil, overloadError))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	f.Restart(t)

	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "bonjour\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	for i, spec := range f.AssigneeAdapter().Specs()[1:] {
		if !strings.Contains(spec.Prompt, changedNote) || !strings.Contains(spec.Prompt, "The greeting is in French.") {
			t.Fatalf("assignee turn %d: the change is lost when its turn fails: %s", i+2, spec.Prompt)
		}
	}
	reviews := f.ReviewerAdapter().Specs()
	if len(reviews) != 2 || !strings.Contains(reviews[1].Prompt, "The greeting is in French.") {
		t.Fatalf("%d reviews, the last without the new objective: %s", len(reviews), reviews[len(reviews)-1].Prompt)
	}
}
