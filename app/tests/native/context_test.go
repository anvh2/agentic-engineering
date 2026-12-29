//go:build nativeacceptance

package native_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	chatapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/go-logr/logr"
)

// installedAdapter resolves claude-agent-acp to a given binary, as the
// managed resolver does once the pinned adapter is installed.
type installedAdapter string

func (a installedAdapter) Resolve(_ context.Context, _, cliPath string) (acpadapter.Launch, error) {
	return acpadapter.Launch{Executable: string(a), Env: map[string]string{"CLAUDE_CODE_EXECUTABLE": cliPath}}, nil
}

// TestNativeChatContext measures the context of a real Claude Direct Chat
// through Antra's chat service and ACP pool: a first "Hi" in a new session
// and a follow-up in the same live session. It costs inference, so it runs
// only when ANTRA_NATIVE_CONTEXT=1, and writes one JSON line per turn to
// ANTRA_CONTEXT_OUT. ANTRA_CONTEXT_PROMPTS (a JSON array) replaces the two
// turns. The same file runs on an older commit for a baseline.
//
//	ANTRA_NATIVE_CONTEXT=1 ANTRA_ACP_ADAPTER=<claude-agent-acp> ANTRA_CLAUDE=<claude> \
//	ANTRA_CONTEXT_PACK=<engineering-knowledge> ANTRA_CONTEXT_WORKSPACE=<repository> \
//	ANTRA_CONTEXT_OUT=<file.jsonl> go test -tags nativeacceptance -run TestNativeChatContext ./tests/native/
func TestNativeChatContext(t *testing.T) {
	if os.Getenv("ANTRA_NATIVE_CONTEXT") != "1" {
		t.Skip("set ANTRA_NATIVE_CONTEXT=1 to run paid native inference")
	}
	env := func(name string) string {
		value := os.Getenv(name)
		if value == "" {
			t.Fatalf("%s is required", name)
		}
		return value
	}
	adapter, claude, pack, workspace, out := env("ANTRA_ACP_ADAPTER"), env("ANTRA_CLAUDE"), env("ANTRA_CONTEXT_PACK"), env("ANTRA_CONTEXT_WORKSPACE"), env("ANTRA_CONTEXT_OUT")
	model := os.Getenv("ANTRA_CONTEXT_MODEL")
	if model == "" {
		model = "opus"
	}
	label := os.Getenv("ANTRA_CONTEXT_LABEL")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	dir := t.TempDir()
	db, err := sqlite.OpenStore(ctx, filepath.Join(dir, "app.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	pool := acpclient.New(time.Minute, logr.Discard())
	pool.SetResolver(installedAdapter(adapter))
	service := chat.New(chat.Config{Timeout: 5 * time.Minute, CacheDir: dir}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
	service.UseHistory(db)
	defer func() {
		if err := errors.Join(service.Close(), db.Close()); err != nil {
			t.Error(err)
		}
	}()
	roleID, err := db.SaveRole(ctx, models.Role{Name: "Developer", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	agentID, err := db.SaveAgent(ctx, models.Agent{Username: "bench", Name: "Bench", RoleID: roleID, Status: models.AgentStatusActive, Harness: models.HarnessClaude})
	if err != nil {
		t.Fatal(err)
	}
	record, err := os.OpenFile(out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer record.Close()

	prompts := []string{"Hi", "Thanks. In one sentence, what does this repository build?"}
	if raw := os.Getenv("ANTRA_CONTEXT_PROMPTS"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &prompts); err != nil || len(prompts) == 0 {
			t.Fatalf("ANTRA_CONTEXT_PROMPTS must be a JSON array of prompts: %v", err)
		}
	}
	for _, text := range prompts {
		request := knowledgeapi.KnowledgeContextRequest{AgentID: strconv.FormatInt(agentID, 10), Root: pack, Role: "Developer", RepositoryDir: workspace}
		prompt := chatapi.ChatAgentPrompt{Harness: models.HarnessClaude, BinaryPath: claude, Model: model, AgentID: agentID, Author: "Owner", Knowledge: request, Text: text}
		started := time.Now()
		result := service.RunAgentPrompt(ctx, prompt, chatapi.ChatEvents{})
		elapsed := time.Since(started)
		if result.Error != "" {
			t.Fatalf("%q: %s", text, result.Error)
		}
		line, err := json.Marshal(map[string]any{
			"label": label, "prompt": text, "model": model, "ms": elapsed.Milliseconds(),
			"session": result.SessionID, "reused": result.SessionReused, "usage": result.ACPUsage, "context": result.ACPContext,
			"output": result.Output,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := record.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s", line)
	}
}
