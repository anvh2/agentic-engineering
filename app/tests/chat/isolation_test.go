package chat_test

import (
	"context"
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
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/go-logr/logr"
)

type launchACP struct {
	launches []agent.LaunchConfig
	texts    []string
	// read, when set, runs inside the turn with the conversation's knowledge
	// directory, as an agent running `antra knowledge show` would.
	read func(dir string)
}

func (a *launchACP) Run(_ context.Context, prompt acpclient.Prompt, emit func(acpclient.Update), onStart func(acpclient.Start)) (acpclient.Result, error) {
	a.launches = append(a.launches, prompt.Launch)
	a.texts = append(a.texts, prompt.Text)
	if a.read != nil && prompt.Environment != nil {
		env, release := prompt.Environment()
		defer release()
		a.read(env["ANTRA_KNOWLEDGE_DIR"])
	}
	onStart(acpclient.Start{})
	emit(acpclient.Update{Text: "Hi."})
	return acpclient.Result{SessionID: "native-1", StopReason: "end_turn"}, nil
}

func (*launchACP) Close() error { return nil }

func (*launchACP) RespondPermission(string, string, string) error {
	return acpclient.ErrApprovalNotPending
}

func (*launchACP) RespondDecision(string, string, acpclient.DecisionAnswer) error {
	return acpclient.ErrApprovalNotPending
}

// Every Claude chat Antra starts, with or without a role, runs under the
// strict isolation, so the console cannot load more than an agent chat.
func TestEveryClaudeChatStartsIsolated(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := &launchACP{}
	dir := t.TempDir()
	db, err := sqlite.OpenStore(ctx, filepath.Join(dir, "app.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	service := chat.New(chat.Config{Timeout: 10 * time.Second, CacheDir: dir}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
	service.UseHistory(db)
	defer func() {
		if err := errors.Join(service.Close(), db.Close()); err != nil {
			t.Fatal(err)
		}
	}()
	agentID := saveChatAgent(t, ctx, db)
	binary := fakeClaude(t)
	if result := service.RunPrompt(ctx, chatapi.ChatPrompt{Harness: models.HarnessClaude, BinaryPath: binary, Text: "Hi"}, chatapi.ChatEvents{}); result.Error != "" {
		t.Fatalf("console: %+v", result)
	}
	request := knowledgeapi.KnowledgeContextRequest{AgentID: strconv.FormatInt(agentID, 10), Root: knowledgePack(t), Role: "Developer"}
	agentPrompt := chatapi.ChatAgentPrompt{Harness: models.HarnessClaude, BinaryPath: binary, AgentID: agentID, Author: "Emma", Knowledge: request, Text: "Hi"}
	if result := service.RunAgentPrompt(ctx, agentPrompt, chatapi.ChatEvents{}); result.Error != "" {
		t.Fatalf("agent chat: %+v", result)
	}
	if len(pool.launches) != 2 {
		t.Fatalf("launches = %+v", pool.launches)
	}
	for i, launch := range pool.launches {
		native := launch.Native()
		if launch.Isolation != agent.IsolationStrict || native.Context == nil || native.Context.AutoMemoryEnabled == nil || *native.Context.AutoMemoryEnabled ||
			!native.Context.DisableClaudeAiConnectors || len(native.DisallowedTools) != 4 {
			t.Fatalf("chat %d started without the strict isolation: %+v %+v", i, launch, native)
		}
	}
}

// The Owner's native harness choice reaches the console and every agent chat,
// and a role's saved exclusion that Codex cannot enforce is announced, not
// refused.
func TestChatFollowsTheOwnersNativeHarnessChoice(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := &launchACP{}
	dir := t.TempDir()
	db, err := sqlite.OpenStore(ctx, filepath.Join(dir, "app.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	service := chat.New(chat.Config{Timeout: 10 * time.Second, CacheDir: dir}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
	service.UseHistory(db)
	choice := agent.IsolationChoice{Mode: agent.IsolationNativeDefaults}
	service.UseLaunchSettings(func(context.Context) (agent.LaunchSettings, error) {
		return agent.LaunchSettings{Isolation: choice}, nil
	})
	service.UsePreferences(func(_ context.Context, _ string, harness models.Harness) ([]string, error) {
		if harness == models.HarnessCodex {
			return []string{"comfy"}, nil
		}
		return nil, nil
	})
	defer func() {
		if err := errors.Join(service.Close(), db.Close()); err != nil {
			t.Fatal(err)
		}
	}()
	agentID := saveChatAgent(t, ctx, db)
	claude := fakeClaude(t)
	if result := service.RunPrompt(ctx, chatapi.ChatPrompt{Harness: models.HarnessClaude, BinaryPath: claude, Text: "Hi"}, chatapi.ChatEvents{}); result.Error != "" {
		t.Fatalf("console: %+v", result)
	}
	request := knowledgeapi.KnowledgeContextRequest{AgentID: strconv.FormatInt(agentID, 10), Root: knowledgePack(t), Role: "Developer"}
	claudePrompt := chatapi.ChatAgentPrompt{Harness: models.HarnessClaude, BinaryPath: claude, AgentID: agentID, Author: "Emma", Knowledge: request, Text: "Hi"}
	if result := service.RunAgentPrompt(ctx, claudePrompt, chatapi.ChatEvents{}); result.Error != "" {
		t.Fatalf("claude chat: %+v", result)
	}
	for i, launch := range pool.launches {
		if launch.Isolation != "" || launch.Fingerprint() != agent.LaunchNative || len(launch.Native().DisallowedTools) != 0 {
			t.Fatalf("chat %d must start with native defaults: %+v", i, launch)
		}
	}

	// A later choice applies to the next session; the earlier launches are unchanged.
	choice = agent.IsolationChoice{Mode: agent.IsolationOptimized}
	if result := service.RunPrompt(ctx, chatapi.ChatPrompt{Harness: models.HarnessClaude, BinaryPath: claude, Text: "Hi"}, chatapi.ChatEvents{}); result.Error != "" {
		t.Fatalf("console: %+v", result)
	}
	if last := pool.launches[len(pool.launches)-1]; last.Isolation != agent.IsolationStrict || pool.launches[0].Isolation != "" {
		t.Fatalf("the next session must follow the new choice: %+v then %+v", pool.launches[0], last)
	}

	codex := fakeCodex(t)
	var activity []string
	events := chatapi.ChatEvents{Chat: func(_, kind, text string) {
		if kind == "activity" {
			activity = append(activity, text)
		}
	}}
	codexPrompt := chatapi.ChatAgentPrompt{Harness: models.HarnessCodex, BinaryPath: codex, AgentID: agentID, Author: "Emma", Knowledge: request, Text: "Hi"}
	before := len(pool.launches)
	if result := service.RunAgentPrompt(ctx, codexPrompt, events); result.Error != "" {
		t.Fatalf("a Codex chat with an exclusion it cannot enforce must run: %+v", result)
	}
	if len(pool.launches) != before+1 || len(pool.launches[before].UnenforcedSkills) != 1 || len(pool.launches[before].ExcludedSkills) != 0 {
		t.Fatalf("launches = %+v", pool.launches)
	}
	if len(activity) == 0 || !strings.Contains(strings.Join(activity, "|"), "not applied") {
		t.Fatalf("the chat must say the exclusion was not applied: %v", activity)
	}
}

func fakeCodex(t *testing.T) string {
	t.Helper()
	script := `#!/bin/sh
case "$1" in
  --version) echo "codex-cli 1.0"; exit 0 ;;
  login) echo "Logged in using ChatGPT"; exit 0 ;;
esac
exit 1
`
	path := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// The mandatory knowledge reaches a chat session's first message only when the
// Owner chose to inline it; otherwise the session lists it and the agent reads it.
func TestChatInlinesTheMandatoryKnowledgeOnlyWhenTheOwnerChoseTo(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	run := func(inline bool) string {
		pool := &launchACP{}
		dir := t.TempDir()
		db, err := sqlite.OpenStore(ctx, filepath.Join(dir, "app.sqlite"), sqlite.DefaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		service := chat.New(chat.Config{Timeout: 10 * time.Second, CacheDir: dir}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
		service.UseHistory(db)
		service.UseLaunchSettings(func(context.Context) (agent.LaunchSettings, error) {
			return agent.LaunchSettings{InlineChatKnowledge: inline}, nil
		})
		defer func() {
			if err := errors.Join(service.Close(), db.Close()); err != nil {
				t.Fatal(err)
			}
		}()
		agentID := saveChatAgent(t, ctx, db)
		request := knowledgeapi.KnowledgeContextRequest{AgentID: strconv.FormatInt(agentID, 10), Root: knowledgePack(t), Role: "Developer"}
		prompt := chatapi.ChatAgentPrompt{Harness: models.HarnessClaude, BinaryPath: fakeClaude(t), AgentID: agentID, Author: "Emma", Knowledge: request, Text: "Hi"}
		if result := service.RunAgentPrompt(ctx, prompt, chatapi.ChatEvents{}); result.Error != "" {
			t.Fatalf("chat: %+v", result)
		}
		if len(pool.texts) != 1 {
			t.Fatalf("texts = %d", len(pool.texts))
		}
		return pool.texts[0]
	}
	if text := run(false); strings.Contains(text, "# DNA") || strings.Contains(text, "Mandatory engineering knowledge") {
		t.Fatalf("on demand must not inject the document:\n%s", text)
	}
	if text := run(true); !strings.Contains(text, "Mandatory engineering knowledge, already loaded") || !strings.Contains(text, "# DNA") {
		t.Fatalf("inline must put the mandatory document in the first message:\n%s", text)
	}
}

// A document the agent read shows up in the chat's knowledge events as an
// observed read; a document that was only listed does not.
func TestChatRecordsWhichKnowledgeTheAgentActuallyRead(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := &launchACP{read: func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, knowledgeapi.ReadsFile), []byte("dna\ndna\n"), 0o600); err != nil {
			t.Error(err)
		}
	}}
	dir := t.TempDir()
	db, err := sqlite.OpenStore(ctx, filepath.Join(dir, "app.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	service := chat.New(chat.Config{Timeout: 10 * time.Second, CacheDir: dir}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
	service.UseHistory(db)
	service.UseAgentAccess(chat.AgentAccess{
		Ready: func() bool { return true },
		Issue: func(int64, int64, int64, string) (map[string]string, func()) { return map[string]string{}, func() {} },
	})
	defer func() {
		if err := errors.Join(service.Close(), db.Close()); err != nil {
			t.Fatal(err)
		}
	}()
	agentID := saveChatAgent(t, ctx, db)
	request := knowledgeapi.KnowledgeContextRequest{AgentID: strconv.FormatInt(agentID, 10), Root: knowledgePack(t), Role: "Developer"}
	result := service.RunAgentPrompt(ctx, chatapi.ChatAgentPrompt{Harness: models.HarnessClaude, BinaryPath: fakeClaude(t), AgentID: agentID, Author: "Emma", Knowledge: request, Text: "Hi"}, chatapi.ChatEvents{})
	if result.Error != "" {
		t.Fatalf("chat: %+v", result)
	}
	var observed, available []string
	for _, event := range result.KnowledgeEvents {
		switch event.Kind {
		case "knowledge.read.observed":
			observed = append(observed, event.DocumentID)
		case "knowledge.available":
			available = append(available, event.DocumentID)
		}
	}
	if len(observed) != 1 || observed[0] != "dna" {
		t.Fatalf("observed reads = %v, want [dna] once; events %+v", observed, result.KnowledgeEvents)
	}
	if len(available) != 1 || available[0] != "dna" {
		t.Fatalf("the document was also available, a distinct fact: %v", available)
	}
}
