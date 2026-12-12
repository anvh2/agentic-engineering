package chat

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/go-logr/logr"
)

// A project can outlive its repository folder. The owner must read that the
// folder is the problem, not the harness.
func TestChatNamesAnUnavailableWorkingFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{
		"deleted folder": filepath.Join(t.TempDir(), "deleted"),
		"not a folder":   file,
	} {
		t.Run(name, func(t *testing.T) {
			service := New(Config{Timeout: time.Minute}, logr.Discard(), nil, knowledge.BuildKnowledgeContext)
			params := runParams{Prompt: chatapi.Prompt{Harness: "Claude", Directory: dir, Text: "hello"}}
			result := service.runPrompt(context.Background(), params, nil)
			if !strings.Contains(result.Error, erp.WorkingFolderUnavailable.Error()) {
				t.Fatalf("error = %q, want the unavailable folder named", result.Error)
			}
			if strings.Contains(result.Error, dir) {
				t.Fatalf("error exposes the private path: %q", result.Error)
			}
		})
	}
}
