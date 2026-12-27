package markdown

import (
	"strings"
	"testing"
)

func TestSnippetShowsTheFirstWordFound(t *testing.T) {
	text := strings.Repeat("İgnore ", 40) + "the  Retry\nschedule " + strings.Repeat("after ", 40)
	got := Snippet(text, "absent", "retry")
	if !strings.Contains(got, "the Retry schedule") || !strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "…") {
		t.Fatalf("snippet = %q", got)
	}
	if got := Snippet("Short text.", "absent", ""); got != "Short text." {
		t.Fatalf("snippet without a match = %q", got)
	}
}
