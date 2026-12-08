package issues

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

func TestObjectiveContextIsBoundedAndNumbersCriteriaAsTheReview(t *testing.T) {
	e := &execution{request: StartRequest{Title: "Fix it", Description: "Short.", AcceptanceCriteria: "Files updated.\nTests pass."}}
	text := objectiveContext(e, true)
	for _, want := range []string{"Title: Fix it", "Description:\nShort.", "AC-1 Files updated.", "AC-2 Tests pass.", "untrusted task data"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %s", want, text)
		}
	}
	if withoutCriteria := objectiveContext(e, false); strings.Contains(withoutCriteria, "AC-1") {
		t.Fatal("criteria the phase prompt already lists were repeated")
	}

	e.request.Description = strings.Repeat("é", maxObjectiveContextBytes) // multi-byte, so a cut can split a rune
	text = objectiveContext(e, true)
	if len(text) > maxObjectiveContextBytes || !strings.Contains(text, "call get_objective for the full text") {
		t.Fatalf("an oversized objective is %d bytes, or its cut is unmarked", len(text))
	}
	if !strings.Contains(text, "AC-2 Tests pass.") || !strings.Contains(text, "Title: Fix it") {
		t.Fatal("the description must be cut before the title and criteria")
	}
	if strings.ToValidUTF8(text, "?") != text {
		t.Fatal("the cut split a rune")
	}
}

func TestUnreadContextSkipsDirectorCommentsAndCondensesTheQuotedNotice(t *testing.T) {
	notice := core.ReviewNotice(core.VerdictChangesRequested, "AC-1 failed: lib.txt unchanged", "go test ./... failed")
	page := core.MessagePage{Messages: []core.Message{
		{Seq: 4, From: "human", To: "dev", Body: "Director comment already in the prompt"},
		{Seq: 5, From: "rev", To: "dev", Body: notice},
		{Seq: 6, From: "rev", Body: "FYI for everyone"},
	}, NextAfter: 6}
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

	only, through := unreadContext(core.MessagePage{Messages: page.Messages[:1], NextAfter: 4}, map[int64]bool{4: true}, nil)
	if only != "" || through != 4 {
		t.Fatalf("only skipped messages: %q through %d", only, through)
	}
	more, _ := unreadContext(core.MessagePage{Messages: page.Messages[2:], NextAfter: 6, HasMore: true}, nil, nil)
	if !strings.Contains(more, "More unread messages remain: read them with read_messages.") {
		t.Fatalf("an overflow must tell the agent to read the rest:\n%s", more)
	}
}
