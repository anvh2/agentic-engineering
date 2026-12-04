package discovery

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// fakeClaude answers the initialize request the way Claude Code does, then
// waits for its input to end like the real CLI.
func fakeClaude(t *testing.T, reply string) string {
	t.Helper()
	script := "#!/bin/sh\nread request\ncat <<'REPLY'\n" + reply + "\nREPLY\ncat >/dev/null\n"
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	return path
}

func TestClaudeModelsComeFromTheCLIWithoutItsOwnDefault(t *testing.T) {
	reply := `{"type":"control_response","response":{"subtype":"success","request_id":"models","response":{"models":[` +
		`{"value":"default","displayName":"Default (recommended)","description":"Sonnet"},` +
		`{"value":"opus","displayName":"Opus","description":"Most capable"},` +
		`{"value":"haiku","description":"Fastest"},` +
		`{"value":"sonnet","displayName":"sonnet","description":"Everyday"}]}}}`
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got, err := claudeModels(ctx, fakeClaude(t, reply))
	if err != nil {
		t.Fatal(err)
	}
	values := []string{}
	for _, m := range got {
		values = append(values, m.Value)
	}
	if !slices.Equal(values, []string{"opus", "haiku", "sonnet"}) {
		t.Fatalf("models = %v", values)
	}
	if got[0].Label != "Opus" || got[1].Label != "Haiku" || got[2].Label != "Sonnet" || got[0].Description != "Most capable" {
		t.Fatalf("labels must fall back to the value: %+v", got)
	}
}

func TestClaudeModelsReportAFailedRequest(t *testing.T) {
	reply := `{"type":"control_response","response":{"subtype":"error","request_id":"models","error":"no"}}`
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := claudeModels(ctx, fakeClaude(t, reply)); err == nil {
		t.Fatal("a failed model list request must not look like an empty list")
	}
}

func TestCodexModelsListOnlyVisibleCatalogEntries(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got, err := codexModels(ctx, fakeCodex(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Value != "listed-model" || got[0].Label != "listed-model" {
		t.Fatalf("hidden models must not be offered: %+v", got)
	}
}
