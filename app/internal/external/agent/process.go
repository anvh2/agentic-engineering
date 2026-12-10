package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"time"
)

const (
	// outputDrain bounds how long the output of a process that has exited may
	// stay open. Only a descendant that inherited it can still hold it then: a
	// server an agent left running must not keep its turn running too.
	outputDrain = 2 * time.Second
	// outputBacklog bounds what is read after the exit. It exceeds what a pipe
	// holds, so everything the process itself wrote is read, while a
	// descendant that keeps writing cannot keep the turn open.
	outputBacklog = 1 << 20
	// leftoverExit is how long what a finished harness left running may take to
	// end by itself, and leftoverTerm how long after SIGTERM, before SIGKILL.
	leftoverExit = 500 * time.Millisecond
	leftoverTerm = 1500 * time.Millisecond
	leftoverPoll = 25 * time.Millisecond
)

// nativeProcess is a started harness. It separates the exit of the harness
// itself from the end of its output, which descendants can hold open.
type nativeProcess struct {
	cmd    *exec.Cmd
	stdout *processOutput
	// exited is closed once the process is gone and waitErr is set.
	exited  chan struct{}
	waitErr error
	// settled is closed once nothing the harness started is known to run.
	settled chan struct{}

	mu sync.Mutex
	// known are the descendants seen while the harness was alive. One that
	// left its process group can be found no other way after it exits.
	known map[processIdentity]struct{}
}

// startProcess starts cmd with its standard output connected to the returned
// process. The caller reads stdout to its end and then calls wait.
func startProcess(cmd *exec.Cmd) (*nativeProcess, error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = writer
	// Bounds the copies of standard input and standard error the same way.
	cmd.WaitDelay = outputDrain
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(err, reader.Close(), writer.Close())
	}
	p := &nativeProcess{cmd: cmd, exited: make(chan struct{}), settled: make(chan struct{}), known: map[processIdentity]struct{}{}}
	p.stdout = &processOutput{file: reader, exited: p.exited}
	// The child has its own copy; ours would keep the stream open forever.
	closeErr := writer.Close()
	go func() {
		err := cmd.Wait()
		if errors.Is(err, exec.ErrWaitDelay) {
			err = nil // a descendant kept a stream open; the process itself succeeded
		}
		p.waitErr = errors.Join(err, closeErr)
		close(p.exited)
		// Wakes a read that started while the process was running.
		_ = reader.SetReadDeadline(time.Now().Add(outputDrain))
		p.endLeftovers()
		close(p.settled)
	}()
	return p, nil
}

// remember notes the descendants the harness has now. Call it when the harness
// reports the end of its work and before it is asked to exit: once it is gone,
// a command in its own session can no longer be traced to it.
func (p *nativeProcess) remember() {
	table, err := processTable()
	if err != nil {
		return // the process group is still ended
	}
	running := map[processIdentity]bool{}
	for _, process := range table {
		running[process.processIdentity] = true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	maps.DeleteFunc(p.known, func(id processIdentity, _ struct{}) bool { return !running[id] })
	for _, process := range descendantsIn(table, p.cmd.Process.Pid) {
		p.known[process] = struct{}{}
	}
}

// leftovers returns what the exited harness left running: descendants seen
// before, and members of its process group. While the group has members its ID
// is not given to a new process, so a process that has that ID now means the
// group is gone and the ID belongs to somebody else.
func (p *nativeProcess) leftovers() []processIdentity {
	table, err := processTable()
	if err != nil {
		return nil
	}
	group := p.cmd.Process.Pid
	reused := slices.ContainsFunc(table, func(process processEntry) bool { return process.pid == group })
	p.mu.Lock()
	defer p.mu.Unlock()
	var left []processIdentity
	for _, process := range table {
		_, known := p.known[process.processIdentity]
		if known || process.group == group && !reused {
			left = append(left, process.processIdentity)
		}
	}
	return left
}

// endLeftovers ends what a harness that has exited left running. Nobody owns
// such a process any more, and it would hold the worktree against the next
// turn. A tool server that is closing down gets the time to do it. A process
// that cannot be signalled stays, and the workspace lease it holds reports it.
func (p *nativeProcess) endLeftovers() {
	for _, step := range []struct {
		wait   time.Duration
		signal syscall.Signal
	}{{leftoverExit, syscall.SIGTERM}, {leftoverTerm, syscall.SIGKILL}} {
		for deadline := time.Now().Add(step.wait); ; time.Sleep(leftoverPoll) {
			left := p.leftovers()
			if len(left) == 0 {
				return
			}
			if time.Now().After(deadline) {
				for _, process := range left {
					_ = syscall.Kill(process.pid, step.signal)
				}
				break
			}
		}
	}
}

// wait returns the process's exit error once it is gone with everything it
// left running, and releases its output. An exit status alone is not an error: callers read it from the state.
func (p *nativeProcess) wait() error {
	<-p.settled
	_ = p.stdout.file.Close()
	var exit *exec.ExitError
	if errors.As(p.waitErr, &exit) {
		return nil
	}
	return p.waitErr
}

// exitedWithin reports whether the process exits before the time is up.
func (p *nativeProcess) exitedWithin(limit time.Duration) bool {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-p.exited:
		return true
	case <-timer.C:
		return false
	}
}

// processOutput reads a process's standard output. After the process exited it
// ends at the first outputDrain without data, or after outputBacklog bytes.
type processOutput struct {
	file    *os.File
	exited  <-chan struct{}
	backlog int
}

func (o *processOutput) Read(b []byte) (int, error) {
	late := false
	select {
	case <-o.exited:
		late = true
		if o.backlog >= outputBacklog {
			return 0, io.EOF
		}
		// Restarted for each read, so a slow consumer never loses output that
		// is already in the pipe.
		if err := o.file.SetReadDeadline(time.Now().Add(outputDrain)); err != nil {
			return 0, err
		}
	default:
	}
	n, err := o.file.Read(b)
	if late {
		o.backlog += n
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		err = io.EOF
	}
	return n, err
}

// writeInput writes one message to a harness's standard input. A harness that
// stopped reading blocks the write as soon as the pipe is full, so ending ctx
// closes the input. The message may then be cut short: the caller must end the
// process when writeInput returns an error.
func writeInput(ctx context.Context, input io.WriteCloser, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = input.Close() })
	_, err := input.Write(data)
	if !stop() {
		return ctx.Err()
	}
	return err
}

// processIdentity names one process. The start time tells it apart from a
// later process that was given the same ID.
type processIdentity struct {
	pid     int
	started time.Time
}

// processEntry is one row of the process table.
type processEntry struct {
	processIdentity
	parent int
	group  int
}

// descendants lists the processes below root, however deep and in whichever
// process group or session they run. It must run while root is alive: a child
// whose parent is gone can no longer be traced to it.
func descendants(root int) ([]processIdentity, error) {
	table, err := processTable()
	if err != nil {
		return nil, err
	}
	return descendantsIn(table, root), nil
}

func descendantsIn(table []processEntry, root int) []processIdentity {
	children := map[int][]processIdentity{}
	for _, process := range table {
		children[process.parent] = append(children[process.parent], process.processIdentity)
	}
	var found []processIdentity
	for queue := []int{root}; len(queue) > 0; queue = queue[1:] {
		for _, child := range children[queue[0]] {
			found = append(found, child)
			queue = append(queue, child.pid)
		}
	}
	return found
}

// killRemaining kills the listed processes that still run. One whose ID now
// belongs to another process is left alone.
func killRemaining(listed []processIdentity) error {
	if len(listed) == 0 {
		return nil
	}
	table, err := processTable()
	if err != nil {
		return err
	}
	running := map[processIdentity]bool{}
	for _, process := range table {
		running[process.processIdentity] = true
	}
	var failed error
	for _, process := range listed {
		if !running[process] {
			continue
		}
		if err := syscall.Kill(process.pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			failed = errors.Join(failed, fmt.Errorf("kill descendant process: %w", err))
		}
	}
	return failed
}

// KillTree kills a process that leads its own group, and everything it
// started. The descendants are listed first: once their parent is gone they
// cannot be found. It does not wait for the exit. macOS answers EPERM for a
// group whose only member already exited and was not waited for yet.
func KillTree(leader int) error {
	listed, listErr := descendants(leader)
	return errors.Join(listErr, signalProcessGroup(leader, syscall.SIGKILL), killRemaining(listed))
}

// kill ends a harness that did not stop when asked, with everything it started.
func (p *nativeProcess) kill() error {
	err := KillTree(p.cmd.Process.Pid)
	if errors.Is(err, syscall.EPERM) && p.exitedWithin(outputDrain) {
		return nil
	}
	return err
}

// stop interrupts the harness, kills it when it has not exited after the grace
// period, and then ends whatever it left running: a background command ignores
// SIGINT, and one in its own session never receives it.
func (p *nativeProcess) stop(grace time.Duration) error {
	pgid := p.cmd.Process.Pid
	listed, listErr := descendants(pgid)
	if err := signalProcessGroup(pgid, syscall.SIGINT); err != nil || !p.exitedWithin(grace) {
		if err := p.kill(); err != nil {
			return err
		}
		<-p.exited
	}
	// The group outlives its leader while it has members, so its ID still
	// names only processes this harness started.
	groupErr := signalProcessGroup(pgid, syscall.SIGKILL)
	if errors.Is(groupErr, syscall.EPERM) {
		groupErr = nil // only members that are already exiting
	}
	return errors.Join(listErr, groupErr, killRemaining(listed))
}
