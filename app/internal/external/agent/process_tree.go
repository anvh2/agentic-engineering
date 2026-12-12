package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"
)

const (
	// leftoverExit is how long what an ended harness left running may take to
	// end by itself, and leftoverTerm how long after SIGTERM, before SIGKILL.
	leftoverExit = 500 * time.Millisecond
	leftoverTerm = 1500 * time.Millisecond
	leftoverPoll = 25 * time.Millisecond
	recordSuffix = ".json"
	// replacementSuffix ends the name of a record that is still being written.
	replacementSuffix = ".tmp"
)

// records says where the trees of this application are recorded, if anywhere.
var records struct {
	sync.Mutex
	dir   string
	every time.Duration
	app   recordedProcess
}

// recordedProcess is a processIdentity on disk.
type recordedProcess struct {
	PID     int   `json:"pid"`
	Started int64 `json:"startedUnixMicro"`
}

func recorded(id processIdentity) recordedProcess {
	return recordedProcess{PID: id.pid, Started: id.started.UnixMicro()}
}

func (r recordedProcess) identity() processIdentity {
	return processIdentity{pid: r.PID, started: time.UnixMicro(r.Started)}
}

// treeRecord is what a later run of the application needs to end a tree whose
// application crashed: who owned it, and exactly which processes it had.
type treeRecord struct {
	App       recordedProcess   `json:"app"`
	Processes []recordedProcess `json:"processes"`
}

// RecordProcesses records every process tree tracked from now on in dir, and
// looks for new descendants at the given interval while its root runs. A
// command that a crash leaves behind can be identified only if it was recorded.
func RecordProcesses(dir string, every time.Duration) error {
	table, err := processTable()
	if err != nil {
		return err
	}
	self := slices.IndexFunc(table, func(p processEntry) bool { return p.pid == os.Getpid() })
	if self < 0 {
		return errors.New("the application is missing from the process table")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create process record directory: %w", err)
	}
	records.Lock()
	defer records.Unlock()
	records.dir, records.every, records.app = dir, every, recorded(table[self].processIdentity)
	return nil
}

// ProcessTree is a process this application started, with its descendants.
type ProcessTree struct {
	root int
	app  recordedProcess
	file string // empty when trees are not recorded
	done chan struct{}
	once sync.Once

	mu sync.Mutex
	// known are the processes seen while the root was alive. One that left its
	// process group can be found no other way once the root is gone.
	known map[processIdentity]struct{}
}

// TrackProcess follows a process that leads its own group and has just been
// started. The caller must call End once it has exited and was waited for.
func TrackProcess(pid int) *ProcessTree {
	records.Lock()
	dir, every, app := records.dir, records.every, records.app
	records.Unlock()
	t := &ProcessTree{root: pid, app: app, done: make(chan struct{}), known: map[processIdentity]struct{}{}}
	if dir == "" {
		return t
	}
	t.file = filepath.Join(dir, strconv.Itoa(app.PID)+"-"+strconv.Itoa(pid)+recordSuffix)
	t.Remember()
	go func() {
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-t.done:
				return
			case <-ticker.C:
				t.Remember()
			}
		}
	}()
	return t
}

// Remember notes the processes the tree has now. Call it when the root reports
// the end of its work and before it is asked to exit: once it is gone, a
// command in its own session can no longer be traced to it.
func (t *ProcessTree) Remember() {
	table, err := processTable()
	if err != nil {
		return // the process group is still ended
	}
	running := identities(table)
	t.mu.Lock()
	defer t.mu.Unlock()
	before := maps.Clone(t.known)
	maps.DeleteFunc(t.known, func(id processIdentity, _ struct{}) bool { return !running[id] })
	for _, process := range table {
		if process.pid == t.root && process.parent == os.Getpid() {
			t.known[process.processIdentity] = struct{}{}
			for _, child := range descendantsIn(table, t.root) {
				t.known[child] = struct{}{}
			}
		}
	}
	if t.file != "" && !maps.Equal(before, t.known) {
		t.saveLocked()
	}
}

// saveLocked replaces the record. A failure is not reported: it costs only the
// recovery after a crash, and the turn itself does not depend on it.
func (t *ProcessTree) saveLocked() {
	record := treeRecord{App: t.app}
	for id := range t.known {
		record.Processes = append(record.Processes, recorded(id))
	}
	data, err := json.Marshal(record)
	if err != nil {
		return
	}
	// Replaced in one step, so a crash leaves the earlier or the later record.
	replacement := t.file + replacementSuffix
	if err := os.WriteFile(replacement, data, 0o600); err == nil {
		_ = os.Rename(replacement, t.file)
	}
}

// End ends what the exited root left running. Nobody owns such a process any
// more, and it would hold the worktree against the next turn. A tool server
// that is closing down gets the time to do it. A process that cannot be
// signalled stays, and the workspace lease it holds reports it.
func (t *ProcessTree) End() {
	t.once.Do(func() {
		close(t.done)
		endProcesses(t.leftovers, leftoverExit)
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.file != "" {
			_ = os.Remove(t.file)
			t.file = ""
		}
	})
}

// leftovers returns the processes seen before that still run, and the members
// of the root's process group. While the group has members its ID is not given
// to a new process, so a process that has that ID now means the group is gone
// and the ID belongs to somebody else.
func (t *ProcessTree) leftovers() []processIdentity {
	table, err := processTable()
	if err != nil {
		return nil
	}
	reused := slices.ContainsFunc(table, func(process processEntry) bool { return process.pid == t.root })
	t.mu.Lock()
	defer t.mu.Unlock()
	var left []processIdentity
	for _, process := range table {
		_, known := t.known[process.processIdentity]
		if known || process.group == t.root && !reused {
			left = append(left, process.processIdentity)
		}
	}
	return left
}

// endProcesses waits for the listed processes to end, then asks them to, then
// kills them. It returns how many were signalled.
func endProcesses(list func() []processIdentity, patience time.Duration) int {
	signalled := map[processIdentity]bool{}
	for _, step := range []struct {
		wait   time.Duration
		signal syscall.Signal
	}{{patience, syscall.SIGTERM}, {leftoverTerm, syscall.SIGKILL}, {leftoverExit, 0}} {
		for deadline := time.Now().Add(step.wait); ; time.Sleep(leftoverPoll) {
			left := list()
			if len(left) == 0 {
				return len(signalled)
			}
			if time.Now().Before(deadline) {
				continue
			}
			if step.signal != 0 {
				for _, process := range left {
					signalled[process] = true
					_ = syscall.Kill(process.pid, step.signal)
				}
			}
			break
		}
	}
	return len(signalled)
}

// EndOrphans ends the process trees recorded in dir whose application is gone,
// and returns how many processes it signalled. It ends only processes whose ID
// and start time were recorded, and their descendants; a tree whose application
// still runs is left alone. A record that cannot be read is kept and reported.
func EndOrphans(dir string) (int, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read process records: %w", err)
	}
	ended := 0
	var failed error
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != recordSuffix || !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		n, err := endOrphan(path)
		ended += n
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("process record %s: %w", entry.Name(), err))
		}
	}
	return ended, failed
}

func endOrphan(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	var record treeRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return 0, err
	}
	table, err := processTable()
	if err != nil {
		return 0, err
	}
	if identities(table)[record.App.identity()] {
		return 0, nil
	}
	found := map[processIdentity]struct{}{}
	for _, process := range record.Processes {
		if process.PID <= 1 {
			return 0, errors.New("the record does not name ordinary processes")
		}
		found[process.identity()] = struct{}{}
	}
	var listErr error
	remaining := func() []processIdentity {
		table, err := processTable()
		if err != nil {
			listErr = err
			return nil
		}
		running := identities(table)
		var left []processIdentity
		for id := range maps.Clone(found) {
			if !running[id] {
				continue
			}
			for _, child := range descendantsIn(table, id.pid) {
				found[child] = struct{}{}
			}
		}
		for id := range found {
			if running[id] {
				left = append(left, id)
			}
		}
		return left
	}
	ended := endProcesses(remaining, 0)
	if listErr != nil {
		return ended, listErr
	}
	if left := remaining(); len(left) > 0 {
		return ended, fmt.Errorf("%d processes could not be ended", len(left))
	}
	// A crash during a save leaves the replacement of the record beside it.
	if err := os.Remove(path + replacementSuffix); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ended, err
	}
	return ended, os.Remove(path)
}

func identities(table []processEntry) map[processIdentity]bool {
	running := make(map[processIdentity]bool, len(table))
	for _, process := range table {
		running[process.processIdentity] = true
	}
	return running
}
