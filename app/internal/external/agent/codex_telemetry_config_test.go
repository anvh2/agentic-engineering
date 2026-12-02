package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateCodexTelemetryConfig(t *testing.T) {
	token := strings.Repeat("ab", 32)
	cfg := CodexTelemetry{Endpoint: "http://127.0.0.1:4318"}
	path, cleanup, err := WriteCodexTelemetryConfig(cfg, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	})
	for name, mode := range map[string]os.FileMode{path: 0600, filepath.Dir(path): 0700} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != mode {
			t.Fatal("unexpected configuration permissions")
		}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(body), "Authorization = \"Bearer "+token+"\"") != 3 {
		t.Fatal("missing authenticated exporter configuration")
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("temporary configuration remains")
	}
}

func TestPrivateCodexTelemetryConfigRejectsInvalidInput(t *testing.T) {
	cfg := CodexTelemetry{Endpoint: "http://127.0.0.1:4318"}
	if path, cleanup, err := WriteCodexTelemetryConfig(cfg, "invalid"); err == nil || path != "" || cleanup != nil {
		t.Fatal("invalid credential accepted")
	}
	cfg.Endpoint = "https://example.com"
	if path, cleanup, err := WriteCodexTelemetryConfig(cfg, strings.Repeat("ab", 32)); err == nil || path != "" || cleanup != nil {
		t.Fatal("invalid endpoint accepted")
	}
}
