package chat_test

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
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

type launchACP struct{ launches []agent.LaunchConfig }

func (a *launchACP) Run(_ context.Context, prompt acpclient.Prompt, emit func(acpclient.Update), onStart func(acpclient.Start)) (acpclient.Result, error) {
	a.launches = append(a.launches, prompt.Launch)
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
		if launch.Isolation != agent.IsolationStrict || native.Context == nil || native.Context.AutoMemoryEnabled ||
			!native.Context.DisableClaudeAiConnectors || len(native.DisallowedTools) != 4 {
			t.Fatalf("chat %d started without the strict isolation: %+v %+v", i, launch, native)
		}
	}
}
