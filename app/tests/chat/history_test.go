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

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
	"github.com/go-logr/logr"

	model "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

const agentID = "00000000-0000-4000-8000-000000000001"

// fakeClaude answers the version and login probes a chat target runs; prompts
// go through the scripted ACP transport and never reach it.
func fakeClaude(t *testing.T) string {
	t.Helper()
	script := `#!/bin/sh
case "$1" in
  --version) echo "fake 1.0"; exit 0 ;;
  auth) echo '{"loggedIn":true}'; exit 0 ;;
esac
exit 1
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
	open := func() (*sqlite.Store, *chat.Service) {
		t.Helper()
		db, err := sqlite.OpenStore(ctx, database, sqlite.DefaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		service := chat.New(chat.Config{Timeout: 30 * time.Second, CacheDir: dir}, logr.Discard(), scriptedACP{started: filepath.Join(dir, "hanging")}, knowledge.BuildKnowledgeContext)
		service.UseHistory(db)
		return db, service
	}
	closeAll := func(db *sqlite.Store, service *chat.Service) {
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
		Harness:  "CLAUDE",
	}
	if err := db.SaveTeamAgents(ctx, []team.Profile{profile}); err != nil {
		t.Fatal(err)
	}
	started := filepath.Join(dir, "hanging")
	binary := fakeClaude(t)
	root := knowledgePack(t)
	ask := func(service *chat.Service, text string) chatapi.Result {
		request := knowledgeapi.KnowledgeContextRequest{AgentID: agentID, Root: root, Role: "Developer"}
		agentPrompt := chatapi.AgentPrompt{
			Harness:    "CLAUDE",
			BinaryPath: binary,
			Author:     "Emma",
			Knowledge:  request,
			Text:       text,
		}
		return service.RunAgentPrompt(ctx, agentPrompt, chatapi.Events{})
	}
	if result := ask(service, "first question"); result.Error != "" || result.Output != "Looking." {
		t.Fatalf("result = %+v", result)
	}

	stopped := make(chan chatapi.Result, 1)
	go func() { stopped <- ask(service, "HANG please") }()
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("the scripted prompt never started")
		case <-time.After(20 * time.Millisecond):
		}
	}
	service.StopPrompt("CLAUDE")
	if result := <-stopped; result.Error == "" {
		t.Fatal("a stopped prompt must report why")
	}

	console := service.RunPrompt(ctx, chatapi.Prompt{Harness: "CLAUDE", BinaryPath: binary, Text: "console question"}, chatapi.Events{})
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
	history, err := service.Conversation(ctx, model.Key{Harness: "CLAUDE"})
	if err != nil || len(history.Messages) != 2 || history.Messages[0].Body != "console question" {
		t.Fatalf("console history = %+v, %v", history.Messages, err)
	}
}

// scriptedACP answers every prompt with "Looking.". A prompt containing HANG
// creates the started file and waits to be stopped, as a long native turn does.
type scriptedACP struct{ started string }

func (a scriptedACP) Run(ctx context.Context, prompt acpclient.Prompt, emit func(acpclient.Update), onStart func(acpclient.Start)) (acpclient.Result, error) {
	if onStart != nil {
		onStart(acpclient.Start{})
	}
	emit(acpclient.Update{Text: "Looking."})
	if strings.Contains(prompt.Text, "HANG") {
		if err := os.WriteFile(a.started, nil, 0o600); err != nil {
			return acpclient.Result{}, err
		}
		<-ctx.Done()
		return acpclient.Result{}, ctx.Err()
	}
	return acpclient.Result{StopReason: "end_turn"}, nil
}

func (scriptedACP) Close() error { return nil }

// recordingACP stands in for the ACP pool: it keeps a session per conversation
// until told to forget it, and records what each prompt would send.
type recordingACP struct {
	live map[string]bool
	sent []string
	// resumes lists the session each new adapter was asked to continue.
	resumes []string
	// failResumed makes a resumed session fail its prompt.
	failResumed bool
}

func (a *recordingACP) Run(_ context.Context, prompt acpclient.Prompt, emit func(acpclient.Update), onStart func(acpclient.Start)) (acpclient.Result, error) {
	reused := a.live[prompt.Conversation]
	a.live[prompt.Conversation] = true
	resumed := !reused && prompt.ResumeSessionID != ""
	if !reused {
		a.resumes = append(a.resumes, prompt.ResumeSessionID)
	}
	if reused || resumed {
		a.sent = append(a.sent, prompt.FollowUp)
	} else {
		a.sent = append(a.sent, prompt.Text)
	}
	onStart(acpclient.Start{Reused: reused, Resumed: resumed})
	result := acpclient.Result{
		SessionID:      "native-1",
		SessionReused:  reused,
		SessionResumed: resumed,
		StopReason:     "end_turn",
	}
	if resumed && a.failResumed {
		delete(a.live, prompt.Conversation)
		return result, errors.New("session is gone")
	}
	emit(acpclient.Update{Text: "The service listens on 8088."})
	return result, nil
}

func (a *recordingACP) Close() error { return nil }

func TestHarnessSessionIsResumedWithRecapOnlyAsFallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dir := t.TempDir()
	db, err := sqlite.OpenStore(ctx, filepath.Join(dir, "app.sqlite"), sqlite.DefaultConfig())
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
		Harness:  "CLAUDE",
	}
	if err := db.SaveTeamAgents(ctx, []team.Profile{profile}); err != nil {
		t.Fatal(err)
	}
	binary, root := fakeClaude(t), knowledgePack(t)
	role := "Developer"
	var activity []string
	// Every call uses a new service over the same database, and the given pool.
	ask := func(pool *recordingACP, text string) chatapi.Result {
		t.Helper()
		service := chat.New(chat.Config{Timeout: 30 * time.Second, CacheDir: dir}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
		service.UseHistory(db)
		request := knowledgeapi.KnowledgeContextRequest{AgentID: agentID, Root: root, Role: role}
		agentPrompt := chatapi.AgentPrompt{
			Harness:    "CLAUDE",
			BinaryPath: binary,
			Author:     "Emma",
			Knowledge:  request,
			Text:       text,
		}
		return service.RunAgentPrompt(ctx, agentPrompt, chatapi.Events{
			Chat: func(_, kind, body string) {
				if kind == "activity" {
					activity = append(activity, body)
				}
			},
		})
	}
	// A new pool has no live session, as after a restart or an idle timeout.
	restart := func() *recordingACP { return &recordingACP{live: map[string]bool{}} }
	remembers := func(sent string) bool { return strings.Contains(sent, "Earlier conversation") }

	first := restart()
	ask(first, "Remember the word heron.")
	ask(first, "Which word?")
	if remembers(first.sent[0]) || remembers(first.sent[1]) || strings.Contains(first.sent[1], "heron") {
		t.Fatalf("a first and a live session need no recap: %q", first.sent)
	}

	restarted := restart()
	result := ask(restarted, "And now?")
	if restarted.resumes[0] != "native-1" || !result.SessionResumed || remembers(restarted.sent[0]) || strings.Contains(restarted.sent[0], "heron") {
		t.Fatalf("the harness session must be resumed with only the follow-up: %q %q", restarted.resumes[0], restarted.sent[0])
	}

	// A resumed session that fails is forgotten; the next one gets the recap.
	broken := restart()
	broken.failResumed = true
	if result := ask(broken, "Still there?"); result.Error == "" {
		t.Fatal("expected the resumed session to fail")
	}
	recovered := restart()
	ask(recovered, "Try again.")
	if recovered.resumes[0] != "" {
		t.Fatalf("a failed session must not be resumed again: %q", recovered.resumes[0])
	}
	for _, want := range []string{"Earlier conversation", "Director: Remember the word heron.", "Emma: The service listens on 8088."} {
		if !strings.Contains(recovered.sent[0], want) {
			t.Fatalf("recap is missing %q in %q", want, recovered.sent[0])
		}
	}
	if strings.Count(recovered.sent[0], "Try again.") != 1 {
		t.Fatal("the current question must not be repeated in the recap")
	}
	if !strings.Contains(strings.Join(activity, "|"), "Restored ") {
		t.Fatalf("activity = %q", activity)
	}

	// A session created for another role is never resumed.
	role = "Reviewer"
	changed := restart()
	ask(changed, "As reviewer now.")
	if changed.resumes[0] != "" || !remembers(changed.sent[0]) {
		t.Fatalf("a changed configuration must start fresh: %q", changed.resumes[0])
	}
}
