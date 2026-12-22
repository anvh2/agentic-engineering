package terminal

import (
	"encoding/base64"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestManualPTYLifecycle(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("Unix PTY")
	}
	var m Manager
	t.Cleanup(m.Close)
	dir := t.TempDir()
	id, err := m.Start(dir, 80, 24)
	if err != nil || id == "" {
		t.Fatalf("start: %q %v", id, err)
	}
	if _, err := m.Start(dir, 80, 24); err == nil {
		t.Fatal("allowed a second session")
	}
	if err := m.Resize(id, 100, 30); err != nil {
		t.Fatal(err)
	}
	if err := m.Write("invalid", "echo bad\n"); err == nil {
		t.Fatal("accepted stale/mismatched id")
	}
	if err := m.Write(id, "printf 'PTY_%s\\n' SUCCESS; pwd; exit 7\n"); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		chunk, err := m.Read(id)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := base64.StdEncoding.DecodeString(chunk.Data)
		if err != nil {
			t.Fatal(err)
		}
		output.Write(raw)
		if chunk.Ended {
			if chunk.ExitCode != 7 || !strings.Contains(output.String(), "PTY_SUCCESS") || !strings.Contains(output.String(), dir) {
				t.Fatalf("exit=%d output=%q", chunk.ExitCode, output.String())
			}
			if err := m.Stop(id); err != nil {
				t.Fatal(err)
			}
			if _, err := m.Read(id); err == nil {
				t.Fatal("read closed terminal")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("terminal did not exit: %q", output.String())
}

func TestTerminalCloseAndDimensions(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("Unix PTY")
	}
	var m Manager
	if _, err := m.Start(t.TempDir(), 0, 24); err == nil {
		t.Fatal("accepted invalid dimensions")
	}
	id, err := m.Start(t.TempDir(), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	m.Close()
	if _, err := m.Read(id); err == nil {
		t.Fatal("terminal still registered after close")
	}
	if _, err := m.Start(t.TempDir(), 80, 24); err == nil {
		t.Fatal("start after app shutdown")
	}
}
