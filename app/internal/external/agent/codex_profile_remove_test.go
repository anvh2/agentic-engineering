package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoveConfirmedCodexOrphan(t *testing.T) {
	home := t.TempDir()
	name := "ae-otel-" + strings.Repeat("a", 32)
	profile := filepath.Join(home, name+".config.toml")
	marker := filepath.Join(home, name+".lease")
	lease, err := createProfileLease(home, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profile, nil, 0600); err != nil {
		t.Fatal(err)
	}
	yes := func() (bool, error) { return true, nil }
	if removed, err := RemoveConfirmedCodexOrphan(home, name, yes); err != nil || removed {
		t.Fatal("active lease must not be removed")
	}
	if err := lease.file.Close(); err != nil {
		t.Fatal(err)
	}
	if removed, err := RemoveConfirmedCodexOrphan(home, name, func() (bool, error) { return false, nil }); err != nil || removed {
		t.Fatal("unconfirmed orphan must not be removed")
	}
	if removed, err := RemoveConfirmedCodexOrphan(home, name, yes); err != nil || !removed {
		t.Fatalf("confirmed orphan recovery failed: %v", err)
	}
	for _, path := range []string{profile, marker} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("artifact remains")
		}
	}
	if removed, err := RemoveConfirmedCodexOrphan(home, name, yes); err != nil || removed {
		t.Fatal("recovery must be idempotent")
	}
}
