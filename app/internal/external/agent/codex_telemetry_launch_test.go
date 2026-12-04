package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareCodexTelemetryArgs(t *testing.T) {
	target := CodexTelemetryTarget{
		Home:   t.TempDir(),
		Config: CodexTelemetry{Endpoint: "http://127.0.0.1:4318"},
		Token:  strings.Repeat("ab", 32),
	}
	for _, original := range [][]string{{"exec", "--json", "-"}, {"exec", "--json", "resume", "session-1", "-"}} {
		args, cleanup, err := prepareCodexTelemetryArgs(original, target)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := cleanup(); err != nil {
				t.Error(err)
			}
		})
		if args[0] != "--profile" || strings.Join(args[2:], " ") != strings.Join(original, " ") ||
			strings.Contains(strings.Join(args, " "), target.Token) {
			t.Fatal("unexpected native arguments")
		}
		path := filepath.Join(target.Home, args[1]+".config.toml")
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
		if err := cleanup(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("profile remains")
		}
	}
}
