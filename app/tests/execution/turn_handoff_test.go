package execution_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// finished is an assignee turn that changes files and ends with a response.
func finished(files map[string]string, response string) agentmock.Response {
	return agentmock.Response{
		Result: agent.TurnResult{FinalText: response},
		Do:     func(_ context.Context, spec agent.TurnSpec) error { return execfixture.WriteFiles(spec, files) },
	}
}

func handoffs(view workflowapi.Execution) []collaborationapi.ConversationMessage {
	var out []collaborationapi.ConversationMessage
	for _, m := range view.Messages {
		if strings.HasPrefix(m.Body, "Handoff:") {
			out = append(out, m)
		}
	}
	return out
}

// The Developer's final response is the handoff of exactly the snapshot the
// runtime captured: it makes no call, and the reviewer gets the text with the
// snapshot it describes. It is recorded once and a restart does not repeat it.
func TestTheFinalResponseIsTheHandoffOfTheCapturedSnapshot(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(finished(change, "Changed the greeting; go test ./... passed."))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), nil))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)

	check := func(view workflowapi.Execution) {
		t.Helper()
		sent := handoffs(view)
		if len(sent) != 1 || sent[0].From != f.Assignee.Username || sent[0].To != f.Reviewer.Username {
			t.Fatalf("handoffs = %+v, want one from the assignee to the reviewer", sent)
		}
		for _, repository := range view.Repositories {
			if repository.SnapshotCommit == "" || !strings.Contains(sent[0].Body, repository.SnapshotCommit) {
				t.Fatalf("the handoff does not name snapshot %q: %s", repository.SnapshotCommit, sent[0].Body)
			}
		}
		if view.Submission != "Changed the greeting; go test ./... passed." {
			t.Fatalf("submission = %q", view.Submission)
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

// An empty response still hands the change over and says that nobody described it.
func TestAnEmptyResponseStillHandsTheChangeOver(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(finished(change, ""))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), nil))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	if sent := handoffs(view); len(sent) != 1 || !strings.Contains(sent[0].Body, "gave no description") {
		t.Fatalf("handoffs = %+v", sent)
	}
}

// A turn that failed never hands over, whatever it wrote or said. The retry's
// response is the handoff.
func TestAFailedTurnIsNeverAHandoff(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	failed := finished(change, "All done.")
	write := failed.Do
	failed.Do = func(ctx context.Context, spec agent.TurnSpec) error {
		return errors.Join(write(ctx, spec), errors.New("native turn failed"))
	}
	f.AssigneeAdapter().Queue(failed)
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseFailed)
	if len(handoffs(view)) != 0 || len(f.ReviewerAdapter().Specs()) != 0 || view.Submission != "" {
		t.Fatalf("a failed turn was handed over: %+v, submission %q", view.Messages, view.Submission)
	}

	f.AssigneeAdapter().Queue(finished(change, "Finished on the retry."))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), nil))
	f.Start(t)
	if sent := handoffs(f.Wait(t, workflowapi.PhaseInReview)); len(sent) != 1 || !strings.Contains(sent[0].Body, "Finished on the retry.") {
		t.Fatalf("handoffs after the retry = %+v", sent)
	}
}

// A credential the response repeats never reaches the reviewer or the store.
func TestAHandoffCarriesNoCredential(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	const key = "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"
	f.AssigneeAdapter().Queue(finished(change, "Done with "+key+"."))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), nil))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	if sent := handoffs(view); len(sent) != 1 || strings.Contains(sent[0].Body, key) || strings.Contains(view.Submission, key) {
		t.Fatalf("the credential was handed over: %+v", sent)
	}
	if strings.Contains(f.ReviewerAdapter().Specs()[0].Prompt, key) {
		t.Fatal("the credential reached the reviewer's prompt")
	}
}
