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
		"a record naming launchd":    {record: encode(treeRecord{App: gone, Processes: []recordedProcess{{PID: 1}}}), kept: true, fails: true},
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
