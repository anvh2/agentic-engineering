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

func TestStageLeasedCodexTelemetryProfile(t *testing.T) {
	home := t.TempDir()
	original := []byte("model = \"existing\"\n")
	config := filepath.Join(home, "config.toml")
	if err := os.WriteFile(config, original, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := CodexTelemetry{Endpoint: "http://127.0.0.1:4318"}
	name, cleanup, err := stageProfile(t, home, cfg, strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	})
	path := filepath.Join(home, name+".config.toml")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("profile missing or permissions incorrect")
	}
	got, err := os.ReadFile(config)
	if err != nil || string(got) != string(original) {
		t.Fatal("original user configuration changed")
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("profile remains after cleanup")
	}
}

// stageProfile stages a leased profile and closes the lease when the test ends.
func stageProfile(t *testing.T, home string, cfg CodexTelemetry, token string) (string, func() error, error) {
	t.Helper()
	name, lease, cleanup, err := StageLeasedCodexTelemetryProfile(home, cfg, token)
	if lease != nil {
		t.Cleanup(func() { _ = lease.Close() })
	}
	return name, cleanup, err
}
