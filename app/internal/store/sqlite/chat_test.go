package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	chat "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestChatHistorySurvivesReopenPerParticipantAndProject(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "chat.sqlite")
	open := func() *Store {
		t.Helper()
		db, err := OpenStore(ctx, path, DefaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	agent := teamapi.Profile{
		ID:       "00000000-0000-4000-8000-000000000001",
		Name:     "Emma",
		Username: "emma",
		Role:     "Developer",
		Harness:  "CODEX",
	}
	if err := db.SaveTeamAgents(ctx, []teamapi.Profile{agent}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveWorkingProjects(ctx, []projectapi.Project{{ID: "project-1", Name: "One"}}); err != nil {
		t.Fatal(err)
	}
	scoped := chatapi.Key{AgentID: agent.ID, ProjectID: "project-1"}
	global := chatapi.Key{AgentID: agent.ID}
	console := chatapi.Key{Harness: "CLAUDE"}
	say := func(key chatapi.Key, body string) {
		t.Helper()
		message := chatapi.Message{
			Role:   chat.Director,
			Author: "You",
			Body:   body,
		}
		reply := chatapi.Message{
			Role:   chat.Agent,
			Author: "Emma",
			Body:   "re: " + body,
			Blocks: []chat.Block{{Kind: "tool", ID: "t1", Label: "git diff", Status: "completed"}},
		}
		if err := db.AppendChatMessages(ctx, key, message, reply); err != nil {
			t.Fatal(err)
		}
	}
	say(scoped, "in project")
	say(global, "outside any project")
	say(console, "console")
	say(scoped, "again")
	if err := db.SaveChatRepository(ctx, scoped, "/src/app"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveChatSession(ctx, scoped, json.RawMessage(`{"sessionId":"s-1"}`)); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSelectedProject(ctx, "project-1"); err != nil {
		t.Fatal(err)
	}
	if err := db.AppendChatMessages(ctx, chatapi.Key{AgentID: "unknown"}, chatapi.Message{Role: chat.Director}); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("unknown agent: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db = open()
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	got, err := db.ChatConversation(ctx, scoped)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 4 || got.Messages[0].Body != "in project" || got.Messages[2].Body != "again" ||
		got.RepositoryDir != "/src/app" || string(got.LastSession) != `{"sessionId":"s-1"}` || got.Messages[1].Blocks[0].Label != "git diff" {
		t.Fatalf("conversation = %+v", got)
	}
	for _, key := range []chatapi.Key{global, console} {
		other, err := db.ChatConversation(ctx, key)
		if err != nil || len(other.Messages) != 2 || other.RepositoryDir != "" {
			t.Fatalf("%+v = %+v, %v", key, other, err)
		}
	}
	if selected, err := db.SelectedProject(ctx); err != nil || selected != "project-1" {
		t.Fatalf("selected project = %q, %v", selected, err)
	}
}

// longChat stores a conversation with much tool output.
func longChat(tb testing.TB, messages int) (*Store, chatapi.Key) {
	tb.Helper()
	db, err := OpenStore(tb.Context(), filepath.Join(tb.TempDir(), "chat.sqlite"), DefaultConfig())
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = db.Close() })
	key := chatapi.Key{Harness: "CLAUDE"}
	output := strings.Repeat("o", 16<<10)
	for i := range messages {
		message := chatapi.Message{
			Role:   chat.Agent,
			Author: "CLAUDE",
			Body:   fmt.Sprintf(" \n\t%d %s", i, strings.Repeat("é", 2000)),
			Blocks: []chat.Block{{Kind: "tool", Label: "go test", Output: output}},
		}
		if err := db.AppendChatMessages(tb.Context(), key, message); err != nil {
			tb.Fatal(err)
		}
	}
	if err := db.SaveChatSession(tb.Context(), key, json.RawMessage(`{"sessionId":"s-1"}`)); err != nil {
		tb.Fatal(err)
	}
	return db, key
}

func TestChatRecollectionIsBounded(t *testing.T) {
	db, key := longChat(t, maxChatMessages+5)
	got, err := db.ChatRecollection(t.Context(), key, 100)
	if err != nil || len(got.Messages) != maxChatMessages || string(got.LastSession) != `{"sessionId":"s-1"}` {
		t.Fatalf("recollection has %d messages, session %s, %v", len(got.Messages), got.LastSession, err)
	}
	for i, message := range got.Messages {
		if !strings.HasPrefix(message.Body, fmt.Sprintf("%d é", i+5)) || utf8.RuneCountInString(message.Body) != 100 || len(message.Blocks) != 0 {
			t.Fatalf("message %d = %q with %d blocks", i, message.Body, len(message.Blocks))
		}
	}
	if empty, err := db.ChatRecollection(t.Context(), chatapi.Key{Harness: "CODEX"}, 100); err != nil || len(empty.Messages) != 0 {
		t.Fatalf("empty = %+v, %v", empty, err)
	}
}

func BenchmarkChatMemory(b *testing.B) {
	db, key := longChat(b, maxChatMessages)
	for name, read := range map[string]func() (chatapi.Conversation, error){
		"conversation": func() (chatapi.Conversation, error) { return db.ChatConversation(b.Context(), key) },
		"recollection": func() (chatapi.Conversation, error) { return db.ChatRecollection(b.Context(), key, 1001) },
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := read(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func pointer[T any](value T) *T { return &value }

// A reply's usage is stored once with the reply. The harness reports its session
// cost cumulatively, so each reply's share is the difference to the previous
// reply of the same live session; the shares add up to the session total and
// nothing is counted twice (#199).
func TestChatUsageIsStoredOncePerReplyAndCostSharesAddUpToTheSession(t *testing.T) {
	ctx := context.Background()
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "chat.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	key := chatapi.Key{Harness: "CLAUDE"}
	reply := func(usage *chatapi.Usage) {
		t.Helper()
		if err := db.AppendChatMessages(ctx, key,
			chatapi.Message{Role: chat.Director, Author: "Director", Body: "q"},
			chatapi.Message{Role: chat.Agent, Author: "CLAUDE", Body: "a", Usage: usage}); err != nil {
			t.Fatal(err)
		}
	}
	tokens := func(input, output int64) chatapi.Usage {
		return chatapi.Usage{
			Provider: "CLAUDE",
			Input:    pointer(input),
			Output:   pointer(output),
		}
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
	if got.Provider != "CLAUDE" || got.Replies != 3 || got.Input != 600 || got.Output != 60 || got.CostReplies != 3 {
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
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "chat.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	key := chatapi.Key{Harness: "CODEX"}
	reply := func(usage chatapi.Usage) {
		t.Helper()
		if err := db.AppendChatMessages(ctx, key, chatapi.Message{Role: chat.Agent, Author: "CODEX", Body: "a", Usage: &usage}); err != nil {
			t.Fatal(err)
		}
	}
	base := chatapi.Usage{
		Provider: "CODEX",
		Input:    pointer(int64(10)),
		Output:   pointer(int64(1)),
	}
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
	if err := db.db.QueryRowContext(ctx, "SELECT count(cost_usd_estimate), count(*) - count(cost_usd_estimate) FROM usage WHERE message_seq IS NOT NULL").Scan(&costs, &nulls); err != nil {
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
