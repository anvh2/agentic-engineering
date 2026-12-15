//go:build !agentmock

package chat_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	chatapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

func TestChatNamesAnUnverifiedHarness(t *testing.T) {
	history, err := sqlite.OpenStore(context.Background(), filepath.Join(t.TempDir(), "chat.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := history.Close(); err != nil {
			t.Error(err)
		}
	})
	service := chat.New(chat.Config{Timeout: time.Minute}, logr.Discard(), nil, knowledge.BuildKnowledgeContext)
	service.UseHistory(history)
	result := service.RunPrompt(context.Background(), chatapi.ChatPrompt{
		Harness:    models.HarnessClaude,
		BinaryPath: filepath.Join(t.TempDir(), "missing-cli"),
		Directory:  t.TempDir(),
		Text:       "hello",
	}, chatapi.ChatEvents{})
	if !strings.Contains(result.Error, erp.HarnessLoginUnverified.Error()) {
		t.Fatalf("error = %q, want the harness login named", result.Error)
	}
}
