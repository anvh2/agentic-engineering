package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"
)

const (
	WatchProcessesArg = "--watch-native-processes"

	WatcherPatience = 10 * time.Second
	watcherDeadline = time.Minute
	watcherPoll     = 50 * time.Millisecond
)

func StartOrphanWatcher(command *exec.Cmd) (io.Closer, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("open the watcher pipe: %w", err)
	}
	command.Stdin = read
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		return nil, errors.Join(fmt.Errorf("start the process watcher: %w", err), read.Close(), write.Close())
	}
	if err := read.Close(); err != nil {
		return nil, errors.Join(err, write.Close())
	}
	go func() { _ = command.Wait() }()
	return write, nil
}

type watchReport struct {
	Time            time.Time       `json:"time"`
	Application     recordedProcess `json:"application"`
	ApplicationGone bool            `json:"applicationGone"`
	Ended           int             `json:"ended"`
	Error           string          `json:"error,omitempty"`
}

func WatchOrphans(in io.Reader, dir, evidence string, patience time.Duration) error {
	report := watchReport{}
	table, err := processTable()
	if err != nil {
		return err
	}
	parent := slices.IndexFunc(table, func(p processEntry) bool { return p.pid == os.Getppid() })
	if parent < 0 || os.Getppid() <= 1 {
		return errors.New("the application that started the watcher is already gone")
	}
	report.Application = recorded(table[parent].processIdentity)
	_, _ = io.Copy(io.Discard, in)

	timer := time.AfterFunc(watcherDeadline, func() { os.Exit(2) })
	defer timer.Stop()
	for deadline := time.Now().Add(patience); ; time.Sleep(watcherPoll) {
		table, err := processTable()
		if err == nil && !identities(table)[report.Application.identity()] {
			report.ApplicationGone = true
			break
		}
		if time.Now().After(deadline) {
			break
		}
	}
	report.Ended, err = EndOrphans(dir)
	if err != nil {
		report.Error = err.Error()
	}
	report.Time = time.Now().UTC()
	return errors.Join(err, appendReport(evidence, report))
}

func appendReport(path string, report watchReport) error {
	line, err := json.Marshal(report)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(append(line, '\n'))
	return errors.Join(err, file.Close())
}
