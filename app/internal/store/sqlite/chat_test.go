package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models/chat"
	"github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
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
