package agent

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const python = "/usr/bin/python3"

// leavingHarness starts a command in its own process group and one in its own
// session, reports its result and then one more line, and exits by itself when
// its input closes.
const leavingHarness = `import subprocess, sys
quiet = dict(stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
group = subprocess.Popen(["/bin/sh", "-c", "trap '' TERM; sleep 60; sleep 60"], **quiet)
session = subprocess.Popen(["/bin/sh", "-c", "trap '' TERM; sleep 60; sleep 60"], start_new_session=True, **quiet)
open(sys.argv[1] + "/group", "w").write(str(group.pid))
open(sys.argv[1] + "/session", "w").write(str(session.pid))
print("result", flush=True)
print("closing", flush=True)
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
	release := make(chan struct{})
	start := time.Now()
	process := ProcessSpec{
		Path: python,
		Args: []string{"-c", leavingHarness, dir},
		// A command in its own session can be traced only while the harness is
		// alive. The line after the result is read once the runner has recorded
		// the tree, so the harness is let go then and not before.
		HoldStdin: release,
		OnLine: func(line []byte) {
			finished = true
			if string(line) == "closing" {
				close(release)
			}
		},
		Finished: func() bool { return finished },
	}
	result, err := RunProcess(t.Context(), process)
	if err != nil || result.ExitCode != 0 || result.Interrupted {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if took := time.Since(start); took > background/4 {
		t.Fatalf("the run took %s", took)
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
	ended := &ProcessTree{root: other.Process.Pid}
	ended.known = map[processIdentity]struct{}{{pid: other.Process.Pid, started: time.Unix(0, 0)}: {}}
	time.Sleep(100 * time.Millisecond)
	if left := ended.leftovers(); len(left) != 0 {
		t.Fatalf("another program's processes are taken for leftovers: %v", left)
	}
}

const orphanEnv = "AE_TEST_ORPHAN_DIR"

// orphanHarness starts a command in its own session and then keeps working.
const orphanHarness = `import subprocess, sys, time
session = subprocess.Popen(["/bin/sh", "-c", "trap '' TERM; sleep 60; sleep 60"], start_new_session=True, close_fds=False)
open(sys.argv[1] + "/session", "w").write(str(session.pid))
time.sleep(60)
`

// TestOrphanHelper is not a test. It is the application that the test below
// kills while its harness runs.
func TestOrphanHelper(t *testing.T) {
	dir := os.Getenv(orphanEnv)
	if dir == "" {
		return
	}
	if err := RecordProcesses(filepath.Join(dir, "processes"), 20*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if os.Getenv(watchEnv) != "" {
		watcher, err := StartOrphanWatcher(watcherCommand(dir, 0))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = watcher.Close() }()
	}
	lease, err := OpenLease(filepath.Join(dir, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = RunProcess(t.Context(), ProcessSpec{Path: python, Args: []string{"-c", orphanHarness, dir}, LeaseFiles: []*os.File{lease}})
}

// crash starts an application with a running harness, kills it, and returns the
// recorded harness and the command the harness started. With watchEnv set in
// env, the application runs the process watcher.
func crash(t *testing.T, dir string, env ...string) (harness, command int) {
	t.Helper()
	app := exec.Command(os.Args[0], "-test.run=^TestOrphanHelper$")
	app.Env = append(append(os.Environ(), orphanEnv+"="+dir), env...)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Process.Kill(); _ = app.Wait() }()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the harness and its command were never recorded")
		}
		files, _ := filepath.Glob(filepath.Join(dir, "processes", "*.json"))
		data, err := os.ReadFile(filepath.Join(dir, "session"))
		if len(files) != 1 || err != nil || len(data) == 0 {
			continue
		}
		command = readPID(t, filepath.Join(dir, "session"))
		raw, err := os.ReadFile(files[0])
		var record treeRecord
		if err != nil || json.Unmarshal(raw, &record) != nil {
			continue
		}
		seen := map[int]bool{}
		for _, process := range record.Processes {
			seen[process.PID] = true
		}
		if !seen[command] {
			continue
		}
		table, err := processTable()
		if err != nil {
			t.Fatal(err)
		}
		for _, process := range table {
			if process.parent == app.Process.Pid && seen[process.pid] {
				return process.pid, command
			}
		}
	}
}

func running(pid int) bool { return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

// After a crash the next start ends exactly what the crashed application
// started, which also frees the locks those processes inherited.
func TestEndOrphansAfterACrash(t *testing.T) {
	needPython(t)
	for name, harnessDies := range map[string]bool{"harness still runs": false, "only its command is left": true} {
		t.Run(name, func(t *testing.T) {
			bystander := shellCommand("sleep 60 & wait")
			if err := bystander.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = KillTree(bystander.Process.Pid); _ = bystander.Wait() })

			dir := t.TempDir()
			harness, command := crash(t, dir)
			t.Cleanup(func() { _ = syscall.Kill(harness, syscall.SIGKILL); _ = syscall.Kill(command, syscall.SIGKILL) })
			if harnessDies {
				_ = syscall.Kill(harness, syscall.SIGKILL)
				if !goneWithin(harness, 2*time.Second) {
					t.Fatal("the harness still runs")
				}
			}
			if !running(command) {
				t.Fatal("the fixture's command did not survive the crash")
			}
			if lease, err := OpenLease(filepath.Join(dir, "lock")); err == nil {
				_ = lease.Close()
				t.Fatal("the fixture's orphan does not hold the lock")
			}

			records := filepath.Join(dir, "processes")
			ended, err := EndOrphans(records)
			if err != nil || ended == 0 {
				t.Fatalf("ended %d, %v", ended, err)
			}
			if running(harness) || running(command) {
				t.Fatalf("harness runs = %t, command runs = %t", running(harness), running(command))
			}
			lease, err := OpenLease(filepath.Join(dir, "lock"))
			if err != nil {
				t.Fatalf("the lock is still held: %v", err)
			}
			_ = lease.Close()
			if !running(bystander.Process.Pid) {
				t.Fatal("a process of somebody else was ended")
			}
			if left, _ := filepath.Glob(filepath.Join(records, "*")); len(left) != 0 {
				t.Fatalf("records remain: %v", left)
			}
			if again, err := EndOrphans(records); again != 0 || err != nil {
				t.Fatalf("a second recovery ended %d, %v", again, err)
			}
		})
	}
}

// A crash between writing a record and putting it in place leaves both files.
func TestEndOrphansRemovesAHalfWrittenRecord(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "1-2.json")
	gone := `{"app":{"pid":2,"startedUnixMicro":1},"processes":[]}`
	for name, content := range map[string]string{path: gone, path + ".tmp": "{"} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if ended, err := EndOrphans(dir); ended != 0 || err != nil {
		t.Fatalf("ended %d, %v", ended, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 0 {
		t.Fatalf("records remain: %v", left)
	}
}

func TestEndOrphansLeavesWhatItCannotIdentify(t *testing.T) {
	other := shellCommand("exec sleep 60")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Process.Kill(); _ = other.Wait() })
	table, err := processTable()
	if err != nil {
		t.Fatal(err)
	}
	self, child := recordedProcess{}, recordedProcess{}
	for _, process := range table {
		switch process.pid {
		case os.Getpid():
			self = recorded(process.processIdentity)
		case other.Process.Pid:
			child = recorded(process.processIdentity)
		}
	}
	gone := recordedProcess{PID: self.PID, Started: self.Started - 1}
	reused := recordedProcess{PID: child.PID, Started: child.Started - 1}
	encode := func(record treeRecord) string {
		data, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for name, test := range map[string]struct {
		record string
		kept   bool
		fails  bool
	}{
		"its application still runs": {record: encode(treeRecord{App: self, Processes: []recordedProcess{child}}), kept: true},
		"the process ID was reused":  {record: encode(treeRecord{App: gone, Processes: []recordedProcess{reused}})},
		"an unreadable record":       {record: "{", kept: true, fails: true},
		"a record naming launchd": {
			record: encode(treeRecord{App: gone, Processes: []recordedProcess{{PID: 1}}}),
			kept:   true,
			fails:  true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "1-2.json")
			if err := os.WriteFile(path, []byte(test.record), 0o600); err != nil {
				t.Fatal(err)
			}
			ended, err := EndOrphans(dir)
			if ended != 0 || (err != nil) != test.fails || !running(other.Process.Pid) {
				t.Fatalf("ended = %d, %v, running = %t", ended, err, running(other.Process.Pid))
			}
			if err != nil && strings.Contains(err.Error(), dir) {
				t.Fatalf("the error names the private directory: %v", err)
			}
			if _, err := os.Stat(path); (err == nil) != test.kept {
				t.Fatalf("record kept = %t, want %t", err == nil, test.kept)
			}
		})
	}
	if ended, err := EndOrphans(filepath.Join(t.TempDir(), "missing")); ended != 0 || err != nil {
		t.Fatalf("no records: %d, %v", ended, err)
	}
}
