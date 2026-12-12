package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	chat "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	working "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestChatHistorySurvivesReopenPerParticipantAndProject(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "chat.sqlite")
	open := func() *Coordination {
		t.Helper()
		db, err := OpenCoordination(ctx, path, DefaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	agent := team.Profile{
		ID:       "00000000-0000-4000-8000-000000000001",
		Name:     "Emma",
		Username: "emma",
		Role:     "Developer",
		Harness:  "Codex",
	}
	if err := db.SaveTeamAgents(ctx, []team.Profile{agent}, false); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveWorkingProjects(ctx, []working.Project{{ID: "project-1", Name: "One"}}, false); err != nil {
		t.Fatal(err)
	}
	scoped := chat.Key{AgentID: agent.ID, ProjectID: "project-1"}
	global := chat.Key{AgentID: agent.ID}
	console := chat.Key{Harness: "Claude"}
	say := func(key chat.Key, body string) {
		t.Helper()
		message := chat.Message{
			Role:   chat.Director,
			Author: "You",
			Body:   body,
		}
		reply := chat.Message{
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
	if err := db.AppendChatMessages(ctx, chat.Key{AgentID: "unknown"}, chat.Message{Role: chat.Director}); !errors.Is(err, store.ErrMissing) {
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
	for _, key := range []chat.Key{global, console} {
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
func longChat(tb testing.TB, messages int) (*Coordination, chat.Key) {
	tb.Helper()
	db, err := OpenCoordination(tb.Context(), filepath.Join(tb.TempDir(), "chat.sqlite"), DefaultConfig())
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = db.Close() })
	key := chat.Key{Harness: "Claude"}
	output := strings.Repeat("o", 16<<10)
	for i := range messages {
		message := chat.Message{Role: chat.Agent, Author: "Claude", Body: fmt.Sprintf(" \n\t%d %s", i, strings.Repeat("é", 2000)),
			Blocks: []chat.Block{{Kind: "tool", Label: "go test", Output: output}}}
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
	if empty, err := db.ChatRecollection(t.Context(), chat.Key{Harness: "Codex"}, 100); err != nil || len(empty.Messages) != 0 {
		t.Fatalf("empty = %+v, %v", empty, err)
	}
}

func BenchmarkChatMemory(b *testing.B) {
	db, key := longChat(b, maxChatMessages)
	for name, read := range map[string]func() (chat.Conversation, error){
		"conversation": func() (chat.Conversation, error) { return db.ChatConversation(b.Context(), key) },
		"recollection": func() (chat.Conversation, error) { return db.ChatRecollection(b.Context(), key, 1001) },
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
