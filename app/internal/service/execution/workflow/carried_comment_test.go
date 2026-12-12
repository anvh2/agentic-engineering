package workflow

import (
	"strings"
	"testing"
)

func TestCarriedBodyFramesOnlyCommentsFromBeforeAFreshStart(t *testing.T) {
	plain := queuedComment{ID: "a", Body: "@dev keep the greeting"}
	if got := carriedBody(plain); got != plain.Body {
		t.Fatalf("a comment of the current attempt must arrive unchanged, got %q", got)
	}
	carried := queuedComment{ID: "b", Body: "@dev Changes requested: add a table", Carried: true}
	got := carriedBody(carried)
	if !strings.HasPrefix(got, "[Carried over:") || !strings.HasSuffix(got, carried.Body) {
		t.Fatalf("a carried comment must keep its text after the provenance notice, got %q", got)
	}
}
