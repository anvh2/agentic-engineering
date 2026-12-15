package agent

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const (
	outputDrain   = 2 * time.Second
	outputBacklog = 1 << 20
)

type nativeProcess struct {
	cmd     *exec.Cmd
	stdout  *processOutput
	exited  chan struct{}
	waitErr error
	settled chan struct{}

	tree *ProcessTree
}

func startProcess(cmd *exec.Cmd) (*nativeProcess, error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = writer
	cmd.WaitDelay = outputDrain
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(err, reader.Close(), writer.Close())
	}
	p := &nativeProcess{
		cmd:     cmd,
		exited:  make(chan struct{}),
		settled: make(chan struct{}),
		tree:    TrackProcess(cmd.Process.Pid),
	}
	p.stdout = &processOutput{file: reader, exited: p.exited}
	closeErr := writer.Close()
	go func() {
		err := cmd.Wait()
		if errors.Is(err, exec.ErrWaitDelay) {
			err = nil
		}
		p.waitErr = errors.Join(err, closeErr)
		close(p.exited)
		_ = reader.SetReadDeadline(time.Now().Add(outputDrain))
		p.tree.End()
		close(p.settled)
	}()
	return p, nil
}

func (p *nativeProcess) wait() error {
	<-p.settled
	_ = p.stdout.file.Close()
	var exit *exec.ExitError
	if errors.As(p.waitErr, &exit) {
		return nil
	}
	return p.waitErr
}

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

type processIdentity struct {
	pid     int
	started time.Time
}

type processEntry struct {
	processIdentity
	parent int
	group  int
}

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

func KillTree(leader int) error {
	listed, listErr := descendants(leader)
	return errors.Join(listErr, signalProcessGroup(leader, syscall.SIGKILL), killRemaining(listed))
}

func (p *nativeProcess) kill() error {
	err := KillTree(p.cmd.Process.Pid)
	if errors.Is(err, syscall.EPERM) && p.exitedWithin(outputDrain) {
		return nil
	}
	return err
}

func (p *nativeProcess) stop(grace time.Duration) error {
	pgid := p.cmd.Process.Pid
	listed, listErr := descendants(pgid)
	if err := signalProcessGroup(pgid, syscall.SIGINT); err != nil || !p.exitedWithin(grace) {
		if err := p.kill(); err != nil {
			return err
		}
		<-p.exited
	}
	groupErr := signalProcessGroup(pgid, syscall.SIGKILL)
	if errors.Is(groupErr, syscall.EPERM) {
		groupErr = nil
	}
	return errors.Join(listErr, groupErr, killRemaining(listed))
}
