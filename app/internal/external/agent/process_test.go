package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// background is how long a fixture's background command would run on its own.
// Every bound below is far shorter, so a run that waits for it fails.
const background = 60 * time.Second

func shell(script string) ProcessSpec {
	return ProcessSpec{Path: "/bin/sh", Args: []string{"-c", script}, Env: []string{"PATH=/usr/bin:/bin"}, OnLine: func([]byte) {}}
}

// A harness that exits ends its turn, whatever it left running.
func TestRunEndsWhenTheHarnessExits(t *testing.T) {
	for name, redirect := range map[string]string{
		"holds both streams": "",
		"holds stderr":       ">/dev/null",
		"holds stdout":       "2>/dev/null",
	} {
		t.Run(name, func(t *testing.T) {
			pidFile := filepath.Join(t.TempDir(), "pid")
			spec := shell(fmt.Sprintf(`sleep %d %s & echo $! > %q; echo first; echo last`, int(background.Seconds()), redirect, pidFile))
			var lines []string
			spec.OnLine = func(line []byte) { lines = append(lines, string(line)) }
			t.Cleanup(func() { _ = syscall.Kill(readPID(t, pidFile), syscall.SIGKILL) })
			start := time.Now()
			result, err := RunProcess(t.Context(), spec)
			if err != nil || result.ExitCode != 0 || result.Interrupted {
				t.Fatalf("result = %+v, %v", result, err)
			}
			if took := time.Since(start); took > background/4 {
				t.Fatalf("the run waited %s for a background command", took)
			}
			if strings.Join(lines, " ") != "first last" {
				t.Fatalf("lines = %q", lines)
			}
		})
	}
}

// Output already in the pipe survives a consumer slower than the drain bound.
func TestRunKeepsTheOutputWrittenBeforeTheExit(t *testing.T) {
	spec := shell(`sleep 60 & i=0; while [ $i -lt 400 ]; do echo "line-$i-0123456789012345678901234567890123456789"; i=$((i+1)); done`)
	seen := 0
	spec.OnLine = func([]byte) {
		if seen++; seen == 1 {
			time.Sleep(outputDrain + 500*time.Millisecond)
		}
	}
	if _, err := RunProcess(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	if seen != 400 {
		t.Fatalf("read %d of 400 lines", seen)
	}
}

// A descendant that never stops writing cannot keep the run open.
func TestRunEndsWhileADescendantKeepsWriting(t *testing.T) {
	spec := shell(`yes & echo $! >&2; exit 0`)
	start := time.Now()
	result, err := RunProcess(t.Context(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if pid, err := strconv.Atoi(strings.TrimSpace(result.StderrTail)); err == nil {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	if took := time.Since(start); took > background/4 {
		t.Fatalf("the run took %s", took)
	}
}

// Stopping a run ends everything the harness started, including a command
// that ignores SIGINT and one that left the harness's process group.
func TestStopLeavesNoDescendant(t *testing.T) {
	python := "/usr/bin/python3"
	if _, err := os.Stat(python); err != nil {
		t.Skip("python3 is needed to start a command in its own session")
	}
	for name, ignore := range map[string]string{
		"harness exits on request": "",
		"harness must be killed":   "signal.signal(signal.SIGINT, signal.SIG_IGN)\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			script := `import signal, subprocess, sys, time
` + ignore + `group = subprocess.Popen(["/bin/sh", "-c", "trap '' INT; sleep 60; sleep 60"])
session = subprocess.Popen(["/bin/sh", "-c", "sleep 60; sleep 60"], start_new_session=True)
open(sys.argv[1] + "/group", "w").write(str(group.pid))
open(sys.argv[1] + "/session", "w").write(str(session.pid))
print("ready", flush=True)
time.sleep(60)
`
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			start := time.Now()
			result, err := RunProcess(ctx, ProcessSpec{Path: python, Args: []string{"-c", script, dir}, Grace: 500 * time.Millisecond,
				OnLine: func([]byte) { cancel() }})
			if err != nil || !result.Interrupted {
				t.Fatalf("result = %+v, %v", result, err)
			}
			if took := time.Since(start); took > background/4 {
				t.Fatalf("stopping took %s", took)
			}
			for _, kind := range []string{"group", "session"} {
				pid := readPID(t, filepath.Join(dir, kind))
				if !goneWithin(pid, 2*time.Second) {
					_ = syscall.Kill(pid, syscall.SIGKILL)
					t.Errorf("the command in the %s still runs", kind)
				}
			}
		})
	}
}

// A listed process whose ID was given to another process is not killed.
func TestKillRemainingChecksTheIdentity(t *testing.T) {
	self := processIdentity{pid: os.Getpid(), started: "Thu Jan  1 00:00:00 1970"}
	if err := killRemaining([]processIdentity{self}); err != nil {
		t.Fatal(err)
	}
}

// A harness that does not read its input cannot hold a stopped turn, and its
// process does not survive the stop.
func TestPersistentStopWhileTheHarnessIgnoresItsInput(t *testing.T) {
	cmd := shellCommand("exec sleep 60")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	process, err := startProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	s := &claudeSession{stdin: stdin, process: process, tail: &tailBuffer{max: 1}, done: make(chan struct{}), grace: 300 * time.Millisecond}
	go s.read()
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	// Larger than any pipe buffer, so the write blocks.
	result, err := s.turn(ctx, strings.Repeat("x", 4<<20), true, nil)
	if !errors.Is(err, context.DeadlineExceeded) || !result.Interrupted {
		t.Fatalf("turn = %+v, %v", result, err)
	}
	s.close(s.grace)
	if took := time.Since(start); took > background/4 {
		t.Fatalf("stopping took %s", took)
	}
	if !goneWithin(cmd.Process.Pid, 2*time.Second) {
		t.Fatal("the harness still runs")
	}
}

// The interrupt request itself is bounded by the grace period.
func TestInterruptIsBoundedWhenTheHarnessIgnoresItsInput(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	process, err := startProcess(shellCommand("exec sleep 60"))
	if err != nil {
		t.Fatal(err)
	}
	s := &claudeSession{stdin: writer, process: process, done: make(chan struct{})}
	go s.read()
	start := time.Now()
	s.interrupt(make(chan struct{}), 200*time.Millisecond)
	if took := time.Since(start); took > background/4 {
		t.Fatalf("the interrupt took %s", took)
	}
	if s.alive() {
		t.Fatal("the harness survived an unanswered interrupt")
	}
}

func shellCommand(script string) *exec.Cmd {
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

func readPID(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

func goneWithin(pid int, limit time.Duration) bool {
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return true
		}
	}
	return false
}
