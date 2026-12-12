package execution_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	collaboration "github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	issues "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Each rejected comment and issue edit answers with its own message (F07).
func TestEachInvalidCommentAndIssueEditHasItsOwnMessage(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	ctx := context.Background()
	view := runToReview(t, f)
	comment := func(id, body string) error {
		_, err := f.Service.Comment(ctx, f.IssueID, id, body)
		return err
	}
	_, wrongAttempt := f.Service.SendConversationMessage(ctx, f.IssueID, uuid.NewString(), "hello", view.Attempt+1, []string{view.Assignee.ID})
	_, longNote := f.Service.Accept(ctx, f.IssueID, strings.Repeat("n", collaboration.MaxSummaryBytes))
	untitled := boardIssue(t, f)
	untitled.Title = " "
	_, noTitle := f.Service.SaveIssue(ctx, untitled)

	messages := map[string]string{}
	for name, tc := range map[string]struct {
		err  error
		want erp.Code
	}{
		"empty comment":      {comment(uuid.NewString(), " "), erp.CommentLengthInvalid},
		"bad request ID":     {comment("not-a-uuid", "hello"), erp.CommentRequestInvalid},
		"wrong attempt":      {wrongAttempt, erp.CommentTargetInvalid},
		"long accept note":   {longNote, erp.AcceptNoteTooLong},
		"issue without name": {noTitle, erp.IssueTitleRequired},
	} {
		// The desktop boundary keeps the specific code, and callers that match the
		// general invalid request code still do.
		if public := issues.PublicError(tc.err); !errors.Is(public, tc.want) {
			t.Fatalf("%s: public error = %v, want %v", name, public, tc.want)
		}
		if !errors.Is(tc.err, issues.ErrInvalidRequest) {
			t.Fatalf("%s no longer matches the invalid request code: %v", name, tc.err)
		}
		if other, seen := messages[tc.want.Error()]; seen {
			t.Fatalf("%s and %s share a message", name, other)
		}
		messages[tc.want.Error()] = name
	}
}
