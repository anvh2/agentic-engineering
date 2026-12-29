package terminal

import (
	"encoding/base64"
	"errors"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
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

// readUntil polls the terminal until the accumulated output matches pattern.
func readUntil(t *testing.T, m *Manager, id string, pattern *regexp.Regexp) []string {
	t.Helper()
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
		if match := pattern.FindStringSubmatch(output.String()); match != nil {
			return match
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no output matching %s: %q", pattern, output.String())
	return nil
}

func processGone(pid int) bool {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}

// Closing the terminal ends every job the shell started, in the foreground or
// the background. Only a job the Owner detaches on purpose may outlive it.
func TestStopEndsForegroundAndBackgroundJobs(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("Unix PTY")
	}
	for name, script := range map[string]string{
		"background": "sleep 987 & echo CHILD_${!}_END\n",
		"foreground": "sh -c 'echo CHILD_$$_END; exec sleep 988'\n",
	} {
		t.Run(name, func(t *testing.T) {
			if name == "background" && runtime.GOOS != "darwin" {
				t.Skip("descendant tracking needs the macOS process table")
			}
			var m Manager
			t.Cleanup(m.Close)
			id, err := m.Start(t.TempDir(), 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			if err := m.Write(id, script); err != nil {
				t.Fatal(err)
			}
			match := readUntil(t, &m, id, regexp.MustCompile(`CHILD_(\d+)_END\r?\n`))
			pid, err := strconv.Atoi(match[1])
			if err != nil {
				t.Fatal(err)
			}
			if err := m.Stop(id); err != nil {
				t.Fatal(err)
			}
			if !processGone(pid) {
				_ = syscall.Kill(pid, syscall.SIGKILL)
				t.Fatalf("%s job %d outlived the closed terminal", name, pid)
			}
		})
	}
}
