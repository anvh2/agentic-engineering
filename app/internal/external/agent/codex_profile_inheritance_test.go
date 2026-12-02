package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexLeaseInheritedByChild(t *testing.T) {
	home := t.TempDir()
	name, lease, cleanup, err := StageLeasedCodexTelemetryProfile(home, CodexTelemetry{Endpoint: "http://127.0.0.1:4318"}, strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// The parent descriptor is deliberately closed below to simulate loss.
		_ = cleanup()
		_ = os.Remove(filepath.Join(home, name+".lease"))
	})
	cmd := exec.Command("/bin/cat")
	cmd.ExtraFiles = []*os.File{lease}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	}()
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := DiscoverUnlockedCodexProfiles(home)
	if err != nil || len(got) != 0 {
		t.Fatalf("live child lease not protected: %v, %v", got, err)
	}
	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	got, err = DiscoverUnlockedCodexProfiles(home)
	if err != nil || len(got) != 1 || got[0] != name {
		t.Fatalf("exited child lease not discoverable: %v, %v", got, err)
	}
}
