package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverUnlockedCodexProfiles(t *testing.T) {
	home := t.TempDir()
	active := "ae-otel-" + strings.Repeat("a", 32)
	orphan := "ae-otel-" + strings.Repeat("b", 32)
	lease, err := createProfileLease(home, active)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lease.close(); err != nil {
			t.Error(err)
		}
	})
	for _, name := range []string{orphan + ".lease", orphan + ".config.toml", "config.toml", "ae-otel-invalid.lease"} {
		if err := os.WriteFile(filepath.Join(home, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	link := "ae-otel-" + strings.Repeat("c", 32) + ".lease"
	if err := os.Symlink(filepath.Join(home, orphan+".lease"), filepath.Join(home, link)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		got, err := DiscoverUnlockedCodexProfiles(home)
		if err != nil || len(got) != 1 || got[0] != orphan {
			t.Fatalf("unexpected recovery candidates: %v, %v", got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, orphan+".config.toml")); err != nil {
		t.Fatal("discovery must not delete profiles")
	}
}
