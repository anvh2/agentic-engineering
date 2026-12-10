package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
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
	// processListTimeout bounds one listing of the system's processes.
	processListTimeout = 2 * time.Second
)

// nativeProcess is a started harness. It separates the exit of the harness
// itself from the end of its output, which descendants can hold open.
type nativeProcess struct {
	cmd    *exec.Cmd
	stdout *processOutput
	// exited is closed once the process is gone and waitErr is set.
	exited  chan struct{}
	waitErr error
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
	p := &nativeProcess{cmd: cmd, exited: make(chan struct{})}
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
	}()
	return p, nil
}

// wait returns the process's exit error once it is gone, and releases its
// output. An exit status alone is not an error: callers read it from the state.
func (p *nativeProcess) wait() error {
	<-p.exited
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
	started string
}

// descendants lists the processes below root, however deep and in whichever
// process group or session they run. It must run while root is alive: a child
// whose parent is gone can no longer be traced to it.
func descendants(root int) ([]processIdentity, error) {
	children, err := processTable()
	if err != nil {
		return nil, err
	}
	var found []processIdentity
	for queue := []int{root}; len(queue) > 0; queue = queue[1:] {
		for _, child := range children[queue[0]] {
			found = append(found, child)
			queue = append(queue, child.pid)
		}
	}
	return found, nil
}

// processTable returns every process by its parent's ID.
func processTable() (map[int][]processIdentity, error) {
	ctx, cancel := context.WithTimeout(context.Background(), processListTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,ppid=,lstart=")
	cmd.Env = []string{"LC_ALL=C"}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	table := map[int][]processIdentity{}
	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		pid, pidErr := strconv.Atoi(fields[0])
		parent, parentErr := strconv.Atoi(fields[1])
		if pidErr != nil || parentErr != nil || pid == cmd.Process.Pid {
			continue
		}
		table[parent] = append(table[parent], processIdentity{pid: pid, started: strings.Join(fields[2:], " ")})
	}
	return table, nil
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
	for _, children := range table {
		for _, process := range children {
			running[process] = true
		}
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
