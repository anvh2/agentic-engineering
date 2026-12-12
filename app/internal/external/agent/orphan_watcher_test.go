package agent

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

const (
	watchEnv         = "AE_TEST_WATCH_DIR"
	watchPatienceEnv = "AE_TEST_WATCH_PATIENCE_MS"
)

// TestWatcherHelper is not a test. It is the process watcher of the
// applications the tests below start.
func TestWatcherHelper(t *testing.T) {
	dir := os.Getenv(watchEnv)
	if dir == "" {
		return
	}
	patience := WatcherPatience
	if ms, err := strconv.Atoi(os.Getenv(watchPatienceEnv)); err == nil {
		patience = time.Duration(ms) * time.Millisecond
	}
	_ = WatchOrphans(os.Stdin, filepath.Join(dir, "processes"), filepath.Join(dir, "watch.log"), patience)
}

// watcherCommand runs TestWatcherHelper for dir; patience 0 keeps the default.
func watcherCommand(dir string, patience time.Duration) *exec.Cmd {
	command := exec.Command(os.Args[0], "-test.run=^TestWatcherHelper$")
	command.Env = append(os.Environ(), orphanEnv+"=", watchEnv+"="+dir)
	if patience > 0 {
		command.Env = append(command.Env, watchPatienceEnv+"="+strconv.FormatInt(patience.Milliseconds(), 10))
	}
	return command
}

// watchReports waits for the watcher of dir to report.
func watchReports(t *testing.T, dir string) []watchReport {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		file, err := os.Open(filepath.Join(dir, "watch.log"))
		if err != nil {
			continue
		}
		var reports []watchReport
		lines := bufio.NewScanner(file)
		for lines.Scan() {
			var report watchReport
			if err := json.Unmarshal(lines.Bytes(), &report); err != nil {
				t.Fatalf("unreadable report %q: %v", lines.Text(), err)
			}
			reports = append(reports, report)
		}
		_ = file.Close()
		if len(reports) > 0 {
			return reports
		}
	}
	t.Fatal("the watcher never reported")
	return nil
}

// A killed application that nobody starts again still has its harness and the
// command the harness detached ended, by its watcher. That the harness and its
// command did not inherit the watcher's pipe is proven too: the watch would
// otherwise never end.
func TestWatcherEndsTheTreesOfAKilledApplication(t *testing.T) {
	needPython(t)
	bystander := shellCommand("sleep 60 & wait")
	if err := bystander.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = KillTree(bystander.Process.Pid); _ = bystander.Wait() })

	dir := t.TempDir()
	harness, command := crash(t, dir, watchEnv+"="+dir)
	t.Cleanup(func() { _ = syscall.Kill(harness, syscall.SIGKILL); _ = syscall.Kill(command, syscall.SIGKILL) })

	reports := watchReports(t, dir)
	if len(reports) != 1 || !reports[0].ApplicationGone || reports[0].Ended == 0 || reports[0].Error != "" {
		t.Fatalf("reports = %+v", reports)
	}
	if running(harness) || running(command) {
		t.Fatalf("harness runs = %t, command runs = %t", running(harness), running(command))
	}
	if !running(bystander.Process.Pid) {
		t.Fatal("a process of somebody else was ended")
	}
	if lease, err := OpenLease(filepath.Join(dir, "lock")); err != nil {
		t.Fatalf("the lock is still held: %v", err)
	} else {
		_ = lease.Close()
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "processes", "*")); len(left) != 0 {
		t.Fatalf("records remain: %v", left)
	}
}

// When the pipe closes while the application still runs, as at a normal
// shutdown or when only the watch is ended, the watcher ends nothing.
func TestWatcherLeavesARunningApplicationAlone(t *testing.T) {
	child := shellCommand("exec sleep 60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	table, err := processTable()
	if err != nil {
		t.Fatal(err)
	}
	record := treeRecord{}
	for _, process := range table {
		switch process.pid {
		case os.Getpid():
			record.App = recorded(process.processIdentity)
		case child.Process.Pid:
			record.Processes = append(record.Processes, recorded(process.processIdentity))
		}
	}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "processes", "1-2.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	watcher, err := StartOrphanWatcher(watcherCommand(dir, 100*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if err := watcher.Close(); err != nil {
		t.Fatal(err)
	}
	reports := watchReports(t, dir)
	if len(reports) != 1 || reports[0].ApplicationGone || reports[0].Ended != 0 || reports[0].Application.PID != os.Getpid() {
		t.Fatalf("reports = %+v", reports)
	}
	if !running(child.Process.Pid) {
		t.Fatal("a process of a running application was ended")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the record of a running application was removed: %v", err)
	}
}
