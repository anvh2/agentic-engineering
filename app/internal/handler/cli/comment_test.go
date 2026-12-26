package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestCommentIsRecordedAsTheRuntimeActorAndIsIdempotent(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	client := h.client(t, projectAgent)
	key := uuid.NewString()
	result, err := client.CommentIssue(ctx, "AEP-1", CommentRequest{Body: "  looks good  ", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	if result.Issue != "AEP-1" || result.Comment.ID == 0 || result.Comment.Actor != "RUNTIME" || result.Comment.Body != "looks good" || result.Disposition != "recorded" {
		t.Fatalf("result = %+v", result)
	}
	if _, err := client.CommentIssue(ctx, "AEP-1", CommentRequest{Body: "looks good", Key: key}); err != nil {
		t.Fatal(err)
	}
	issue, err := client.GetIssue(ctx, "AEP-1")
	if err != nil || len(issue.Issue.Comments) != 1 {
		t.Fatalf("comments after a retry = %+v, %v", issue.Issue.Comments, err)
	}
	if notified, _ := h.backend.snapshot(); len(notified) != 2 || notified[0] != 1 {
		t.Fatalf("notified = %v", notified)
	}
	for name, req := range map[string]CommentRequest{
		"blank":     {Body: "  "},
		"too long":  {Body: strings.Repeat("x", 16<<10+1)},
		"bad key":   {Body: "x", Key: "not-a-uuid"},
		"upper key": {Body: "x", Key: strings.ToUpper(uuid.NewString())},
	} {
		if _, err := client.CommentIssue(ctx, "AEP-1", req); code(err) != CodeInvalid {
			t.Errorf("%s = %v", name, err)
		}
	}
	if _, err := client.CommentIssue(ctx, "OTH-2", CommentRequest{Body: "x"}); code(err) != CodeForbidden {
		t.Fatalf("other project = %v", err)
	}
	if _, err := client.CommentIssue(ctx, "AEP-77", CommentRequest{Body: "x"}); code(err) != CodeNotFound {
		t.Fatalf("missing = %v", err)
	}
}

func TestCommentCommand(t *testing.T) {
	h := newHarness(t)
	exit, stdout, _ := h.run(t, projectAgent, "issue", "comment", "AEP-1", "--body", "done with step 1")
	if exit != ExitOK || !strings.HasPrefix(stdout, "Commented on AEP-1") {
		t.Fatalf("comment: %d %q", exit, stdout)
	}
	exit, stdout, _ = h.run(t, projectAgent, "issue", "comment", "AEP-1", "--body", "x", "--key", "bad", "--json")
	if exit != ExitUsage || !strings.Contains(stdout, `"code": "invalid_argument"`) {
		t.Fatalf("bad key: %d %q", exit, stdout)
	}
	exit, _, _ = h.run(t, projectAgent, "issue", "get", "AEP-1")
	if exit != ExitOK {
		t.Fatalf("get after comment = %d", exit)
	}
}

func TestCommentCommandOnDoneIssue(t *testing.T) {
	h := newHarness(t)
	done := h.backend.seed(1, "Accepted", models.IssueStatusDone)
	exit, stdout, stderr := h.run(t, projectAgent, "issue", "comment", done.Key, "--body", "Verified integration")
	if exit != ExitOK || !strings.Contains(stdout, "Comment recorded on "+done.Key) || !strings.Contains(stdout, "issue stays Done") {
		t.Fatalf("comment: %d %q %q", exit, stdout, stderr)
	}
}
