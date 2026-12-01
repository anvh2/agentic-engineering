package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	model "github.com/anvh2/agentic-engineering/app/internal/models/chat"
	"github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

const agentID = "00000000-0000-4000-8000-000000000001"

// fakeClaude answers like Claude Code. A prompt containing HANG waits to be
// stopped after its first text.
func fakeClaude(t *testing.T, started string) string {
	t.Helper()
	script := `#!/bin/sh
case "$1" in
  --version) echo "fake 1.0"; exit 0 ;;
  auth) echo '{"loggedIn":true}'; exit 0 ;;
esac
prompt=$(cat)
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Looking."}]}}'
case "$prompt" in
  *HANG*) : > "` + started + `"; exec sleep 30 ;;
esac
echo '{"type":"result","subtype":"success","result":"Looking."}'
`
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func knowledgePack(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	manifest := map[string]any{
		"schemaVersion": 1,
		"id":            "engineering-knowledge",
		"version":       "1.0.0",
		"status":        "approved",
		"entries": []map[string]any{{
			"id":     "dna",
			"path":   "ENGINEERING.md",
			"kind":   "engineering",
			"load":   "bootstrap",
			"status": "approved",
		}},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{"manifest.json": raw, "ENGINEERING.md": []byte("# DNA")} {
		if err := os.WriteFile(filepath.Join(root, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestNativeChatIsStoredAcrossRestarts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dir := t.TempDir()
	database := filepath.Join(dir, "app.sqlite")
	open := func() (*sqlite.Coordination, *chat.Service) {
		t.Helper()
		db, err := sqlite.OpenCoordination(ctx, database, sqlite.DefaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		// The JSONL path needs no ACP adapter.
		service := chat.New(chat.Config{Timeout: 30 * time.Second, CacheDir: dir, Legacy: true}, logr.Discard(), noACP{})
		service.UseHistory(db)
		return db, service
	}
	closeAll := func(db *sqlite.Coordination, service *chat.Service) {
		t.Helper()
		if err := service.Close(); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	db, service := open()
	profile := team.Profile{
		ID:       agentID,
		Name:     "Emma",
		Username: "emma",
		Role:     "Developer",
		Harness:  "Claude",
	}
	if err := db.SaveTeamAgents(ctx, []team.Profile{profile}, false); err != nil {
		t.Fatal(err)
	}
	started := filepath.Join(dir, "hanging")
	binary := fakeClaude(t, started)
	root := knowledgePack(t)
	ask := func(service *chat.Service, text string) chat.Result {
		request := knowledge.KnowledgeContextRequest{AgentID: agentID, Root: root, Role: "Developer"}
		return service.RunAgentPrompt(ctx, chat.AgentPrompt{
			Harness:    "Claude",
			BinaryPath: binary,
			Author:     "Emma",
			Knowledge:  request,
			Text:       text,
		}, chat.Events{})
	}
	if result := ask(service, "first question"); result.Error != "" || result.Output != "Looking." {
		t.Fatalf("result = %+v", result)
	}

	stopped := make(chan chat.Result, 1)
	go func() { stopped <- ask(service, "HANG please") }()
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("the fake CLI never started")
		case <-time.After(20 * time.Millisecond):
		}
	}
	service.StopPrompt("Claude")
	if result := <-stopped; result.Error == "" {
		t.Fatal("a stopped prompt must report why")
	}

	console := service.RunPrompt(ctx, chat.Prompt{Harness: "Claude", BinaryPath: binary, Text: "console question"}, chat.Events{})
	if console.Error != "" {
		t.Fatalf("console = %+v", console)
	}
	closeAll(db, service)

	db, service = open()
	defer closeAll(db, service)
	conversation, err := service.Conversation(ctx, model.Key{AgentID: agentID})
	if err != nil {
		t.Fatal(err)
	}
	var transcript []string
	for _, message := range conversation.Messages {
		transcript = append(transcript, string(message.Role)+" "+message.Author+": "+message.Body)
	}
	want := []string{"DIRECTOR You: first question", "AGENT Emma: Looking.", "DIRECTOR You: HANG please", "AGENT Emma: Looking."}
	if strings.Join(transcript, "|") != strings.Join(want, "|") {
		t.Fatalf("transcript = %q", transcript)
	}
	if conversation.Messages[1].Error != "" || conversation.Messages[3].Error == "" || len(conversation.Messages[1].Blocks) != 1 {
		t.Fatalf("replies = %+v", conversation.Messages)
	}
	history, err := service.Conversation(ctx, model.Key{Harness: "Claude"})
	if err != nil || len(history.Messages) != 2 || history.Messages[0].Body != "console question" {
		t.Fatalf("console history = %+v, %v", history.Messages, err)
	}
}

// noACP satisfies the ACP dependency, which the JSONL path never calls.
type noACP struct{}

func (noACP) Run(context.Context, acpclient.Prompt, func(acpclient.Update), func(bool)) (acpclient.Result, error) {
	return acpclient.Result{}, errors.New("ACP is not used by this test")
}

func (noACP) Close() error { return nil }

// recordingACP stands in for the ACP pool: it keeps a session per conversation
// until told to forget it, and records what each prompt would send.
type recordingACP struct {
	live map[string]bool
	sent []string
}

func (a *recordingACP) Run(_ context.Context, prompt acpclient.Prompt, emit func(acpclient.Update), onStart func(bool)) (acpclient.Result, error) {
	reused := a.live[prompt.Conversation]
	a.live[prompt.Conversation] = true
	if reused {
		a.sent = append(a.sent, prompt.FollowUp)
	} else {
		a.sent = append(a.sent, prompt.Text)
	}
	onStart(reused)
	emit(acpclient.Update{Text: "The service listens on 8088."})
	return acpclient.Result{SessionID: "s", SessionReused: reused, StopReason: "end_turn"}, nil
}

func (a *recordingACP) Close() error { return nil }

func TestNewNativeSessionRemembersAndLiveSessionPaysNothing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dir := t.TempDir()
	db, err := sqlite.OpenCoordination(ctx, filepath.Join(dir, "app.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	profile := team.Profile{
		ID:       agentID,
		Name:     "Emma",
		Username: "emma",
		Role:     "Developer",
		Harness:  "Claude",
	}
	if err := db.SaveTeamAgents(ctx, []team.Profile{profile}, false); err != nil {
		t.Fatal(err)
	}
	binary, root := fakeClaude(t, filepath.Join(dir, "unused")), knowledgePack(t)
	var activity []string
	ask := func(pool *recordingACP, text string) {
		t.Helper()
		service := chat.New(chat.Config{Timeout: 30 * time.Second, CacheDir: dir}, logr.Discard(), pool)
		service.UseHistory(db)
		request := knowledge.KnowledgeContextRequest{AgentID: agentID, Root: root, Role: "Developer"}
		result := service.RunAgentPrompt(ctx, chat.AgentPrompt{
			Harness:    "Claude",
			BinaryPath: binary,
			Author:     "Emma",
			Knowledge:  request,
			Text:       text,
		}, chat.Events{Chat: func(_, kind, body string) {
			if kind == "activity" {
				activity = append(activity, body)
			}
		}})
		if result.Error != "" {
			t.Fatalf("result = %+v", result)
		}
	}
	first := &recordingACP{live: map[string]bool{}}
	ask(first, "Which port does the service use?")
	ask(first, "And in staging?")
	// A restart or an idle timeout leaves a new pool with no live session.
	restarted := &recordingACP{live: map[string]bool{}}
	ask(restarted, "What did I ask first?")

	if strings.Contains(first.sent[0], "Earlier conversation") {
		t.Fatal("a first prompt has nothing to recap")
	}
	if strings.Contains(first.sent[1], "Earlier conversation") || strings.Contains(first.sent[1], "Which port") {
		t.Fatalf("a live session already remembers: %q", first.sent[1])
	}
	for _, want := range []string{"Earlier conversation", "Director: Which port does the service use?", "Emma: The service listens on 8088.", "Director: And in staging?"} {
		if !strings.Contains(restarted.sent[0], want) {
			t.Fatalf("new session is missing %q in %q", want, restarted.sent[0])
		}
	}
	if strings.Count(restarted.sent[0], "What did I ask first?") != 1 {
		t.Fatal("the current question must not be repeated in the recap")
	}
	if !strings.Contains(strings.Join(activity, "|"), "Restored 4 earlier messages") {
		t.Fatalf("activity = %q", activity)
	}
}
