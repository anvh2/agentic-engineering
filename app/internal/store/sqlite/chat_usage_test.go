package sqlite

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	chat "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
)

func pointer[T any](value T) *T { return &value }

// A reply's usage is stored once with the reply. The harness reports its session
// cost cumulatively, so each reply's share is the difference to the previous
// reply of the same live session; the shares add up to the session total and
// nothing is counted twice (#199).
func TestChatUsageIsStoredOncePerReplyAndCostSharesAddUpToTheSession(t *testing.T) {
	ctx := context.Background()
	db, err := OpenCoordination(ctx, filepath.Join(t.TempDir(), "chat.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	key := chat.Key{Harness: "Claude"}
	reply := func(usage *chat.Usage) {
		t.Helper()
		if err := db.AppendChatMessages(ctx, key,
			chat.Message{Role: chat.Director, Author: "Director", Body: "q"},
			chat.Message{Role: chat.Agent, Author: "Claude", Body: "a", Usage: usage}); err != nil {
			t.Fatal(err)
		}
	}
	tokens := func(input, output int64) chat.Usage {
		return chat.Usage{Provider: "Claude", Source: chat.SourceACP, Input: pointer(input), Output: pointer(output)}
	}
	first, second, third := tokens(100, 10), tokens(200, 20), tokens(300, 30)
	first.SessionCost, second.SessionCost, third.SessionCost = pointer(0.010), pointer(0.025), pointer(0.045)
	second.SessionReused, third.SessionReused = true, true
	reply(&first)
	reply(&second)
	reply(&third)
	// A reply the harness reported nothing for adds no row and no zero.
	reply(nil)

	summary, err := db.ChatUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Providers) != 1 {
		t.Fatalf("providers = %+v", summary.Providers)
	}
	got := summary.Providers[0]
	if got.Provider != "Claude" || got.Replies != 3 || got.Input != 600 || got.Output != 60 || got.CostReplies != 3 {
		t.Fatalf("totals = %+v", got)
	}
	if math.Abs(got.CostUSD-0.045) > 1e-9 {
		t.Fatalf("cost = %v, want the session total 0.045, not the sum of the cumulative figures", got.CostUSD)
	}
	if summary.Unrecorded != 1 {
		t.Fatalf("unrecorded = %d, want the one reply without usage", summary.Unrecorded)
	}
}

// A cost that cannot be derived stays unknown: a reused session with no earlier
// figure, a counter that went down, and a harness that reports none.
func TestChatCostThatCannotBeDerivedIsUnknownNotZero(t *testing.T) {
	ctx := context.Background()
	db, err := OpenCoordination(ctx, filepath.Join(t.TempDir(), "chat.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	key := chat.Key{Harness: "Codex"}
	reply := func(usage chat.Usage) {
		t.Helper()
		if err := db.AppendChatMessages(ctx, key, chat.Message{Role: chat.Agent, Author: "Codex", Body: "a", Usage: &usage}); err != nil {
			t.Fatal(err)
		}
	}
	base := chat.Usage{Provider: "Codex", Source: chat.SourceACP, Input: pointer(int64(10)), Output: pointer(int64(1))}
	// Reused session, nothing earlier to subtract from.
	reused := base
	reused.SessionCost, reused.SessionReused = pointer(0.5), true
	reply(reused)
	// A new session starts its counter with the reply.
	started := base
	started.SessionCost = pointer(0.2)
	reply(started)
	// The counter went down inside a reused session.
	down := base
	down.SessionCost, down.SessionReused = pointer(0.1), true
	reply(down)
	// No cost reported at all.
	reply(base)

	var costs, nulls int
	if err := db.db.QueryRowContext(ctx, "SELECT count(cost_usd_estimate), count(*) - count(cost_usd_estimate) FROM usage WHERE message_id IS NOT NULL").Scan(&costs, &nulls); err != nil {
		t.Fatal(err)
	}
	if costs != 1 || nulls != 3 {
		t.Fatalf("derived costs = %d, unknown = %d; want only the started session's 0.2 and three unknown", costs, nulls)
	}
	summary, err := db.ChatUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary.Providers[0]; got.Replies != 4 || got.CostReplies != 1 || math.Abs(got.CostUSD-0.2) > 1e-9 {
		t.Fatalf("totals = %+v", got)
	}
}
