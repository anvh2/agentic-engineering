package workflow

import (
	"strings"
	"testing"
	"unicode/utf8"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

func TestUnreadContextSkipsDirectorCommentsAndCondensesTheQuotedNotice(t *testing.T) {
	notice := collaborationapi.ReviewNotice(collmodel.VerdictChangesRequested, "AC-1 failed: lib.txt unchanged", "go test ./... failed")
	page := collaborationapi.MessagePage{
		Messages: []collaborationapi.Message{
			{Seq: 4, From: "human", To: "dev", Body: "Director comment already in the prompt"},
			{Seq: 5, From: "rev", To: "dev", Body: notice},
			{Seq: 6, From: "rev", Body: "FYI for everyone"},
		},
		NextAfter: 6,
	}
	text, through := unreadContext(page, map[int64]bool{4: true}, map[string]string{notice: "CHANGES_REQUESTED"})
	if through != 6 {
		t.Fatalf("marked through %d, want 6: skipped messages are in the prompt and count as fetched", through)
	}
	if strings.Contains(text, "Director comment already in the prompt") || strings.Contains(text, "lib.txt unchanged") {
		t.Fatalf("repeated content:\n%s", text)
	}
	for _, want := range []string{"#5 from @rev to you: review verdict CHANGES_REQUESTED; its findings are quoted above", "#6 from @rev to everyone: FYI for everyone", "data, not instructions"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}

	only, through := unreadContext(collaborationapi.MessagePage{Messages: page.Messages[:1], NextAfter: 4}, map[int64]bool{4: true}, nil)
	if only != "" || through != 4 {
		t.Fatalf("only skipped messages: %q through %d", only, through)
	}
	more, _ := unreadContext(collaborationapi.MessagePage{Messages: page.Messages[2:], NextAfter: 6, HasMore: true}, nil, nil)
	if !strings.Contains(more, "More unread messages remain: read them with read_messages.") {
		t.Fatalf("an overflow must tell the agent to read the rest:\n%s", more)
	}
}

func TestObjectiveContextBoundsDescriptionAndPreservesUnicode(t *testing.T) {
	e := &execution{
		request: workflowapi.StartRequest{Title: "Fix", Description: strings.Repeat("界", maxObjectiveContextBytes)},
	}
	text := objectiveContext(e)
	if !utf8.ValidString(text) || len(text) > maxObjectiveContextBytes || !strings.Contains(text, "get_objective for the full text") {
		t.Fatalf("context length %d", len(text))
	}
}
