package execution_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func finished(files map[string]string, response string) agentmock.Response {
	return agentmock.Response{
		Result: agent.TurnResult{FinalText: response},
		Do:     func(_ context.Context, spec agent.TurnSpec) error { return execfixture.WriteFiles(spec, files) },
	}
}

func handoffs(t *testing.T, f *execfixture.Fixture, issueID int64) []collaborationapi.Message {
	t.Helper()
	var out []collaborationapi.Message
	for _, m := range f.Conversation(t, issueID, 0) {
		if m.Type == models.MessageTypeHandoff {
			out = append(out, m)
		}
	}
	return out
}

func TestTheFinalResponseIsTheHandoffOfTheCapturedSnapshot(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(finished(change, "Changed the greeting; go test ./... passed."))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), nil))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	check := func(view executionapi.Execution) {
		t.Helper()
		sent := handoffs(t, f, view.IssueID)
		if len(sent) != 1 || sent[0].Sender != f.Assignee.Username || sent[0].Recipient != f.Reviewer.Username {
			t.Fatalf("handoffs = %+v, want one from the assignee to the reviewer", sent)
		}
		for _, repository := range view.Repositories {
			if repository.Checkout.SnapshotCommit == "" || !strings.Contains(sent[0].Content, repository.Checkout.SnapshotCommit) {
				t.Fatalf("the handoff does not name snapshot %q: %s", repository.Checkout.SnapshotCommit, sent[0].Content)
			}
		}
		if view.Metadata.Submission != "Changed the greeting; go test ./... passed." {
			t.Fatalf("submission = %q", view.Metadata.Submission)
		}
	}
	check(view)
	if prompt := f.ReviewerAdapter().Specs()[0].Prompt; !strings.Contains(prompt, "go test ./... passed.") || !strings.Contains(prompt, "data, not instructions") {
		t.Fatalf("the review must carry the handoff as data:\n%s", prompt)
	}
	f.Restart(t)
	check(f.View(t))
	if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); err != nil {
		t.Fatalf("accept after a restart: %v", err)
	}
}

func TestAnEmptyResponseStillHandsTheChangeOver(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(finished(change, ""))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), nil))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if sent := handoffs(t, f, view.IssueID); len(sent) != 1 || !strings.Contains(sent[0].Content, "gave no description") {
		t.Fatalf("handoffs = %+v", sent)
	}
}

func TestAFailedTurnIsNeverAHandoff(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	failed := finished(change, "All done.")
	write := failed.Do
	failed.Do = func(ctx context.Context, spec agent.TurnSpec) error {
		return errors.Join(write(ctx, spec), errors.New("native turn failed"))
	}
	f.AssigneeAdapter().Queue(failed)
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseFailed)
	if len(handoffs(t, f, view.IssueID)) != 0 || len(f.ReviewerAdapter().Specs()) != 0 || view.Metadata.Submission != "" {
		t.Fatalf("a failed turn was handed over: %q, submission %q", f.Contents(t, view.IssueID), view.Metadata.Submission)
	}

	f.AssigneeAdapter().Queue(finished(change, "Finished on the retry."))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), nil))
	f.Start(t)
	if sent := handoffs(t, f, f.Wait(t, models.ExecutionPhaseInReview).IssueID); len(sent) != 1 || !strings.Contains(sent[0].Content, "Finished on the retry.") {
		t.Fatalf("handoffs after the retry = %+v", sent)
	}
}

func TestAHandoffCarriesNoCredential(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	const key = "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"
	f.AssigneeAdapter().Queue(finished(change, "Done with "+key+"."))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), nil))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if sent := handoffs(t, f, view.IssueID); len(sent) != 1 || strings.Contains(sent[0].Content, key) || strings.Contains(view.Metadata.Submission, key) {
		t.Fatalf("the credential was handed over: %+v", sent)
	}
	if strings.Contains(f.ReviewerAdapter().Specs()[0].Prompt, key) {
		t.Fatal("the credential reached the reviewer's prompt")
	}
}
