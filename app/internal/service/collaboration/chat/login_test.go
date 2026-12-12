//go:build !agentmock

package chat

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// The scripted harness of a mock build is always connected, so only a native
// build can meet an unverified login.
func TestChatNamesAnUnverifiedHarness(t *testing.T) {
	service := New(Config{Timeout: time.Minute}, logr.Discard(), nil)
	params := runParams{Prompt: Prompt{
		Harness:    "Claude",
		BinaryPath: filepath.Join(t.TempDir(), "missing-cli"),
		Directory:  t.TempDir(),
		Text:       "hello",
	}}
	result := service.runPrompt(context.Background(), params, nil)
	if !strings.Contains(result.Error, erp.HarnessLoginUnverified.Error()) {
		t.Fatalf("error = %q, want the harness login named", result.Error)
	}
}
