package chat_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	chatapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/go-logr/logr"
)

// budgetACP mimics the ACP pool's choice of prompt text: the first turn of
// a conversation opens a session and receives the full prompt; a later turn
// while that session lives (or after it is resumed) receives the follow-up.
type budgetACP struct {
	mu      sync.Mutex
	live    map[string]bool
	resume  bool
	prompts []sentPrompt
}

type sentPrompt struct {
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	Env       bool   `json:"cli"`
	Knowledge string `json:"-"`
}

func (a *budgetACP) Run(_ context.Context, prompt acpclient.Prompt, emit func(acpclient.Update), onStart func(acpclient.Start)) (acpclient.Result, error) {
	a.mu.Lock()
	reused := a.live[prompt.Conversation]
	resumed := !reused && a.resume && prompt.ResumeSessionID != ""
	if a.live == nil {
		a.live = map[string]bool{}
	}
	a.live[prompt.Conversation] = true
	sent := sentPrompt{Kind: "new", Text: prompt.Text}
	switch {
	case reused:
		sent.Kind = "reused"
	case resumed:
		sent.Kind = "resumed"
	}
	if (reused || resumed) && prompt.FollowUp != "" {
		sent.Text = prompt.FollowUp
	}
	if !reused && prompt.Environment != nil {
		env, release := prompt.Environment()
		sent.Env = env["ANTRA_CLI_TOKEN"] != ""
		sent.Knowledge = env["ANTRA_KNOWLEDGE_DIR"]
		release()
	}
	a.prompts = append(a.prompts, sent)
	a.mu.Unlock()
	if onStart != nil {
		onStart(acpclient.Start{Reused: reused, Resumed: resumed})
	}
	emit(acpclient.Update{Text: "Done."})
	return acpclient.Result{SessionID: "native-1", StopReason: "end_turn"}, nil
}

func (*budgetACP) Close() error { return nil }
func (*budgetACP) RespondPermission(string, string, string) error {
	return acpclient.ErrApprovalNotPending
}
func (*budgetACP) RespondDecision(string, string, acpclient.DecisionAnswer) error {
	return acpclient.ErrApprovalNotPending
}

// The turns of an audited conversation: three in one live native session,
// then one after a restart that resumes it and one after a restart that
// cannot.
var budgetTurns = []string{
	"Review how the chat asks for permission before a tool runs.",
	"What should change first?",
	"Thanks. Summarize that in two lines.",
	"Continue from where we stopped.",
	"Continue from where we stopped.",
}

// initialOverheadLimit bounds what Antra adds to the first prompt of a
// native session, in bytes, without a recap: about 250 tokens at Antra's
// four bytes per token estimate. The recap that a fresh session after a
// restart carries is bounded separately.
const initialOverheadLimit = 1000

// TestAgentChatPromptBudget keeps Antra's own context small: the first
// prompt carries a short opening and a pointer to on-demand knowledge, a
// follow-up carries only the Owner's words, and the recap of earlier turns
// goes only to a native session that does not remember them.
func TestAgentChatPromptBudget(t *testing.T) {
	prompts := capturePrompts(t, knowledgePack(t), "")
	if len(prompts) != len(budgetTurns) {
		t.Fatalf("prompts = %d, want %d", len(prompts), len(budgetTurns))
	}
	kinds := []string{"new", "reused", "reused", "resumed", "new"}
	for i, prompt := range prompts {
		if prompt.Kind != kinds[i] {
			t.Fatalf("turn %d kind = %q, want %q", i+1, prompt.Kind, kinds[i])
		}
	}
	first := prompts[0]
	if !strings.HasSuffix(first.Text, "--- User request ---\n"+budgetTurns[0]) {
		t.Fatalf("first prompt does not end with the request:\n%s", first.Text)
	}
	if overhead := len(first.Text) - len(budgetTurns[0]); overhead > initialOverheadLimit {
		t.Fatalf("first prompt overhead = %d bytes, limit %d:\n%s", overhead, initialOverheadLimit, first.Text)
	}
	for _, want := range []string{"antra knowledge show --required", "antra --help"} {
		if !strings.Contains(first.Text, want) {
			t.Fatalf("first prompt lacks %q:\n%s", want, first.Text)
		}
	}
	if strings.Contains(first.Text, "# DNA") {
		t.Fatalf("first prompt injects a knowledge document:\n%s", first.Text)
	}
	if !first.Env || first.Knowledge == "" {
		t.Fatalf("first session env: cli=%v knowledge=%q", first.Env, first.Knowledge)
	}
	if _, err := os.Stat(filepath.Join(first.Knowledge, knowledgeapi.IndexFile)); err != nil {
		t.Fatalf("knowledge index: %v", err)
	}
	for i := 1; i <= 3; i++ {
		if prompts[i].Text != budgetTurns[i] {
			t.Fatalf("turn %d (%s) adds context: %q", i+1, prompts[i].Kind, prompts[i].Text)
		}
	}
	fresh := prompts[4]
	if !strings.Contains(fresh.Text, budgetTurns[0]) {
		t.Fatalf("fresh session after restart lacks the recap:\n%s", fresh.Text)
	}
	if !strings.HasSuffix(fresh.Text, "--- User request ---\n"+budgetTurns[4]) {
		t.Fatalf("fresh prompt does not end with the request:\n%s", fresh.Text)
	}
}

// TestAgentChatContextCapture records the exact text Antra sends to the
// native session for the AERL context audit. It runs only when
// ANTRA_CONTEXT_PACK names a knowledge pack and ANTRA_CONTEXT_OUT a file.
func TestAgentChatContextCapture(t *testing.T) {
	pack, out := os.Getenv("ANTRA_CONTEXT_PACK"), os.Getenv("ANTRA_CONTEXT_OUT")
	if pack == "" || out == "" {
		t.Skip("set ANTRA_CONTEXT_PACK and ANTRA_CONTEXT_OUT to capture")
	}
	prompts := capturePrompts(t, pack, os.Getenv("ANTRA_CONTEXT_REPO"))
	raw, err := json.MarshalIndent(prompts, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// capturePrompts runs budgetTurns through agent chat as a Developer and
// returns what each native session received.
func capturePrompts(t *testing.T, pack, repo string) []sentPrompt {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	db, err := sqlite.OpenStore(ctx, filepath.Join(dir, "app.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	agentID := saveChatAgent(t, ctx, db)
	binary := fakeClaude(t)
	open := func(acp *budgetACP) chat.Service {
		service := chat.New(chat.Config{Timeout: 30 * time.Second, CacheDir: dir}, logr.Discard(), acp, knowledge.BuildKnowledgeContext)
		service.UseHistory(db)
		service.UseAgentAccess(chat.AgentAccess{
			Ready: func() bool { return true },
			Issue: func(int64, int64, int64, string) (map[string]string, func()) {
				return map[string]string{"ANTRA_CLI_TOKEN": "t", "ANTRA_CLI_SOCKET": "/tmp/s"}, func() {}
			},
		})
		return service
	}
	ask := func(service chat.Service, text string) {
		t.Helper()
		request := knowledgeapi.KnowledgeContextRequest{
			AgentID: strconv.FormatInt(agentID, 10), Root: pack, Role: "Developer",
			RepositoryDir: repo, Task: text,
		}
		result := service.RunAgentPrompt(ctx, chatapi.ChatAgentPrompt{
			Harness: models.HarnessClaude, BinaryPath: binary, AgentID: agentID, Author: "Emma",
			Knowledge: request, Text: text,
		}, chatapi.ChatEvents{})
		if result.Error != "" {
			t.Fatalf("%q: %s", text, result.Error)
		}
	}
	closeService := func(service chat.Service) {
		t.Helper()
		if err := service.Close(); err != nil {
			t.Fatal(err)
		}
	}
	live := &budgetACP{}
	service := open(live)
	for _, text := range budgetTurns[:3] {
		ask(service, text)
	}
	closeService(service)
	resumed := &budgetACP{resume: true}
	service = open(resumed)
	ask(service, budgetTurns[3])
	closeService(service)
	fresh := &budgetACP{}
	service = open(fresh)
	ask(service, budgetTurns[4])
	closeService(service)
	return append(append(live.prompts, resumed.prompts...), fresh.prompts...)
}
