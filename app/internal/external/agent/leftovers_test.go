package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

const python = "/usr/bin/python3"

// leavingHarness starts a command in its own process group and one in its own
// session, reports its result, and exits by itself when its input closes.
const leavingHarness = `import subprocess, sys
quiet = dict(stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
group = subprocess.Popen(["/bin/sh", "-c", "trap '' TERM; sleep 60; sleep 60"], **quiet)
session = subprocess.Popen(["/bin/sh", "-c", "trap '' TERM; sleep 60; sleep 60"], start_new_session=True, **quiet)
open(sys.argv[1] + "/group", "w").write(str(group.pid))
open(sys.argv[1] + "/session", "w").write(str(session.pid))
print("result", flush=True)
sys.stdin.read()
`

func needPython(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(python); err != nil {
		t.Skip("python3 is needed to start a command in its own session")
	}
}

func wantGone(t *testing.T, dir string) {
	t.Helper()
	for _, kind := range []string{"group", "session"} {
		pid := readPID(t, filepath.Join(dir, kind))
		if !goneWithin(pid, 2*time.Second) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Errorf("the command in its own %s outlived the harness", kind)
		}
	}
}

// A turn that ends normally leaves nothing behind that could keep changing the
// worktree or hold it against the next turn.
func TestAFinishedRunLeavesNoDescendant(t *testing.T) {
	needPython(t)
	dir := t.TempDir()
	finished := false
	start := time.Now()
	result, err := RunProcess(t.Context(), ProcessSpec{
		Path: python, Args: []string{"-c", leavingHarness, dir},
		OnLine:   func([]byte) { finished = true },
		Finished: func() bool { return finished },
	})
	if err != nil || result.ExitCode != 0 || result.Interrupted {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if took := time.Since(start); took > background/4 {
		t.Fatalf("the run took %s", took)
	}
	wantGone(t, dir)
}

func TestAClosedSessionLeavesNoDescendant(t *testing.T) {
	needPython(t)
	dir := t.TempDir()
	cmd := exec.Command(python, "-c", leavingHarness, dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	process, err := startProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	s := &claudeSession{stdin: stdin, process: process, done: make(chan struct{})}
	s.setHandler(func([]byte) { close(ready) })
	go s.read()
	<-ready
	s.close(DefaultGrace)
	if code := s.exitCode(); code != 0 {
		t.Fatalf("the harness did not exit by itself: %d", code)
	}
	wantGone(t, dir)
}

// A tool server that closes down on its own is not cut short.
func TestALeftoverMayFinishByItself(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note")
	spec := shell(`(trap '' TERM; sleep 0.2; echo saved > "` + note + `") >/dev/null 2>&1 & echo done`)
	if _, err := RunProcess(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(note); err != nil || string(data) != "saved\n" {
		t.Fatalf("note = %q, %v", data, err)
	}
}

// The ID of an ended harness, and so of its group, can be given to another
// program. That program and its children are left alone.
func TestAReusedGroupIsNotALeftover(t *testing.T) {
	other := shellCommand("sleep 60 & wait")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = KillTree(other.Process.Pid); _ = other.Wait() })
	ended := &nativeProcess{cmd: &exec.Cmd{Process: &os.Process{Pid: other.Process.Pid}}}
	ended.known = map[processIdentity]struct{}{{pid: other.Process.Pid, started: time.Unix(0, 0)}: {}}
	time.Sleep(100 * time.Millisecond)
	if left := ended.leftovers(); len(left) != 0 {
		t.Fatalf("another program's processes are taken for leftovers: %v", left)
	}
}
