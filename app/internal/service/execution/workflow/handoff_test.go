package workflow

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The final response is the handoff. An empty one says so, and a long one is
// bounded without losing or splitting a dispute the reviewer has to weigh.
func TestHandoffTextBoundsTheFinalResponse(t *testing.T) {
	if got := handoffText(" \n"); got != "The assignee gave no description of this change." {
		t.Fatalf("empty response = %q", got)
	}
	if got := handoffText("  Changed the greeting.\n"); got != "Changed the greeting." {
		t.Fatalf("short response = %q", got)
	}
	// The dispute starts just before the bound.
	dispute := "DISPUTE: the finding on lib.txt; `cat lib.txt` prints v2"
	got := handoffText(strings.Repeat("é", maxHandoffBytes/2-5) + "\n" + dispute + "\n" + strings.Repeat("x", maxHandoffBytes))
	if !utf8.ValidString(got) || len(got) > maxHandoffBytes+maxQuotedLines*(maxQuotedLine+8)+64 {
		t.Fatalf("bounded response has %d bytes, valid=%t", len(got), utf8.ValidString(got))
	}
	if lines := disputeLines(got); len(lines) != 1 || lines[0] != dispute || !strings.Contains(got, "[cut by the runtime]") {
		t.Fatalf("disputes = %q", lines)
	}
}
