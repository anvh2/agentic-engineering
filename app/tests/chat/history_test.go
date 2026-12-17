package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	chatapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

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

func saveChatAgent(t *testing.T, ctx context.Context, db *sqlite.Store) int64 {
	t.Helper()
	roleID, err := db.SaveRole(ctx, models.Role{Name: "Developer", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	agentID, err := db.SaveAgent(ctx, models.Agent{
		Username: "emma",
		Name:     "Emma",
		RoleID:   roleID,
		Status:   models.AgentStatusActive,
		Harness:  models.HarnessClaude,
	})
	if err != nil {
		t.Fatal(err)
	}
	return agentID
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
	open := func() (*sqlite.Store, chat.Service) {
		t.Helper()
		db, err := sqlite.OpenStore(ctx, database, sqlite.DefaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		service := chat.New(chat.Config{Timeout: 30 * time.Second, CacheDir: dir}, logr.Discard(), scriptedACP{started: filepath.Join(dir, "hanging")}, knowledge.BuildKnowledgeContext)
		service.UseHistory(db)
		return db, service
	}
	closeAll := func(db *sqlite.Store, service chat.Service) {
		t.Helper()
		if err := service.Close(); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	db, service := open()
	agentID := saveChatAgent(t, ctx, db)
	started := filepath.Join(dir, "hanging")
	binary := fakeClaude(t)
	root := knowledgePack(t)
	ask := func(service chat.Service, text string) chatapi.ChatResult {
		request := knowledgeapi.KnowledgeContextRequest{AgentID: strconv.FormatInt(agentID, 10), Root: root, Role: "Developer"}
		agentPrompt := chatapi.ChatAgentPrompt{
			Harness:    models.HarnessClaude,
			BinaryPath: binary,
			AgentID:    agentID,
			Author:     "Emma",
			Knowledge:  request,
			Text:       text,
		}
		return service.RunAgentPrompt(ctx, agentPrompt, chatapi.ChatEvents{})
	}
	if result := ask(service, "first question"); result.Error != "" || result.Output != "Looking." {
		t.Fatalf("result = %+v", result)
	}

	stopped := make(chan chatapi.ChatResult, 1)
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
	service.StopPrompt(models.HarnessClaude)
	if result := <-stopped; result.Error == "" {
		t.Fatal("a stopped prompt must report why")
	}

	console := service.RunPrompt(ctx, chatapi.ChatPrompt{Harness: models.HarnessClaude, BinaryPath: binary, Text: "console question"}, chatapi.ChatEvents{})
	if console.Error != "" {
		t.Fatalf("console = %+v", console)
	}
	closeAll(db, service)

	db, service = open()
	defer closeAll(db, service)
	conversation, err := service.Conversation(ctx, chatapi.ChatKey{AgentID: agentID})
	if err != nil {
		t.Fatal(err)
	}
	var transcript []string
	for _, message := range conversation.Messages {
		transcript = append(transcript, string(message.SenderType)+" "+message.Sender+": "+message.Content)
	}
	want := []string{"HUMAN human: first question", "AGENT Emma: Looking.", "HUMAN human: HANG please", "AGENT Emma: Looking."}
	if strings.Join(transcript, "|") != strings.Join(want, "|") {
		t.Fatalf("transcript = %q", transcript)
	}
	if conversation.Messages[1].Metadata.Error != "" || conversation.Messages[3].Metadata.Error == "" || len(conversation.Messages[1].Metadata.Blocks) != 1 {
		t.Fatalf("replies = %+v", conversation.Messages)
	}
	history, err := service.Conversation(ctx, chatapi.ChatKey{Harness: models.HarnessClaude})
	if err != nil || len(history.Messages) != 2 || history.Messages[0].Content != "console question" {
		t.Fatalf("console history = %+v, %v", history.Messages, err)
	}
}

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

func (scriptedACP) RespondPermission(string, string, string) error {
	return acpclient.ErrApprovalNotPending
}

func (scriptedACP) RespondDecision(string, string, acpclient.DecisionAnswer) error {
	return acpclient.ErrApprovalNotPending
}

type recordingACP struct {
	live        map[string]bool
	sent        []string
	resumes     []string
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

func (a *recordingACP) RespondDecision(string, string, acpclient.DecisionAnswer) error {
	return acpclient.ErrApprovalNotPending
}

func (a *recordingACP) RespondPermission(string, string, string) error {
	return acpclient.ErrApprovalNotPending
}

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
	agentID := saveChatAgent(t, ctx, db)
	binary, root := fakeClaude(t), knowledgePack(t)
	role := "Developer"
	var activity []string
	ask := func(pool *recordingACP, text string) chatapi.ChatResult {
		t.Helper()
		service := chat.New(chat.Config{Timeout: 30 * time.Second, CacheDir: dir}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
		service.UseHistory(db)
		request := knowledgeapi.KnowledgeContextRequest{AgentID: strconv.FormatInt(agentID, 10), Root: root, Role: role}
		agentPrompt := chatapi.ChatAgentPrompt{
			Harness:    models.HarnessClaude,
			BinaryPath: binary,
			AgentID:    agentID,
			Author:     "Emma",
			Knowledge:  request,
			Text:       text,
		}
		return service.RunAgentPrompt(ctx, agentPrompt, chatapi.ChatEvents{
			Chat: func(_, kind, body string) {
				if kind == "activity" {
					activity = append(activity, body)
				}
			},
		})
	}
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

	role = "Reviewer"
	changed := restart()
	ask(changed, "As reviewer now.")
	if changed.resumes[0] != "" || !remembers(changed.sent[0]) {
		t.Fatalf("a changed configuration must start fresh: %q", changed.resumes[0])
	}
}
