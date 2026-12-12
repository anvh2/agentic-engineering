package core_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
)

// UnreadMessages reads what read_messages without a cursor would, bounded,
// and leaves the cursor alone; MarkFetched advances it monotonically.
func TestUnreadMessagesAreBoundedAndOnlyMarkedFetchedExplicitly(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var seqs []int64
	for i := range 3 {
		m, err := f.svc.PostHumanMessage(ctx, f.obj.ID, "codex-developer", fmt.Sprintf("note %d %s", i, strings.Repeat("x", 90)), fmt.Sprintf("k%d", i))
		if err != nil {
			t.Fatal(err)
		}
		seqs = append(seqs, m.Seq)
	}
	bodies := func(page collaborationapi.MessagePage) []int64 {
		var out []int64
		for _, m := range page.Messages {
			out = append(out, m.Seq)
		}
		return out
	}
	read := func(maxBytes int) collaborationapi.MessagePage {
		t.Helper()
		page, err := f.svc.UnreadMessages(ctx, f.codex, maxBytes)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}

	full := read(0)
	if !slices.Equal(bodies(full), seqs) || full.HasMore || full.NextAfter != seqs[2] {
		t.Fatalf("unread = %v has_more=%v next=%d", bodies(full), full.HasMore, full.NextAfter)
	}
	if again := read(0); !slices.Equal(bodies(again), seqs) {
		t.Fatalf("reading moved the cursor: %v", bodies(again))
	}

	bounded := read(250) // two bodies of ~97 bytes fit, the third does not
	if !slices.Equal(bodies(bounded), seqs[:2]) || !bounded.HasMore || bounded.NextAfter != seqs[1] {
		t.Fatalf("bounded = %v has_more=%v next=%d", bodies(bounded), bounded.HasMore, bounded.NextAfter)
	}

	if err := f.svc.MarkFetched(ctx, f.codex, bounded.NextAfter); err != nil {
		t.Fatal(err)
	}
	if rest := read(0); !slices.Equal(bodies(rest), seqs[2:]) {
		t.Fatalf("after mark = %v", bodies(rest))
	}
	for _, seq := range []int64{0, seqs[0]} { // zero is a no-op; the cursor never moves back
		if err := f.svc.MarkFetched(ctx, f.codex, seq); err != nil {
			t.Fatal(err)
		}
	}
	if rest := read(0); !slices.Equal(bodies(rest), seqs[2:]) {
		t.Fatalf("cursor moved back: %v", bodies(rest))
	}

	// The reviewer's inbox is its own: none of the assignee's messages.
	if page, err := f.svc.UnreadMessages(ctx, f.claude, 0); err != nil || len(page.Messages) != 0 {
		t.Fatalf("reviewer unread = %+v %v", page, err)
	}
}
