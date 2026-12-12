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
	// WatchProcessesArg, as the first argument, starts the application binary
	// as the watcher of its native processes instead of the application.
	WatchProcessesArg = "--watch-native-processes"

	// WatcherPatience is how long the watcher waits, once its pipe closes, for
	// the application to leave the process table: a normal shutdown can still
	// be ending its turns. watcherDeadline bounds the whole cleanup.
	WatcherPatience = 10 * time.Second
	watcherDeadline = time.Minute
	watcherPoll     = 50 * time.Millisecond
)

// StartOrphanWatcher starts command as the watcher of this application's
// process trees (ADR-009). The watcher gets the read end of a pipe as its
// standard input; this application keeps the write end, which the kernel
// closes when the application ends for any reason, SIGKILL included. The pipe
// is opened close-on-exec, so no native harness inherits it and keeps it open.
// Closing the returned file ends the watch.
func StartOrphanWatcher(command *exec.Cmd) (io.Closer, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("open the watcher pipe: %w", err)
	}
	command.Stdin = read
	// Its own session, so a signal to the application's process group does not
	// end the watcher with it.
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		return nil, errors.Join(fmt.Errorf("start the process watcher: %w", err), read.Close(), write.Close())
	}
	if err := read.Close(); err != nil {
		return nil, errors.Join(err, write.Close())
	}
	go func() { _ = command.Wait() }() // reaps a watcher that ends before the application
	return write, nil
}

// watchReport is the evidence the watcher leaves: one JSON line per watch.
type watchReport struct {
	Time            time.Time       `json:"time"`
	Application     recordedProcess `json:"application"`
	ApplicationGone bool            `json:"applicationGone"`
	Ended           int             `json:"ended"`
	Error           string          `json:"error,omitempty"`
}

// WatchOrphans is the watcher's whole work. It blocks until in reaches end of
// file, waits up to patience for the application that started it to end, then
// ends the trees recorded in dir whose application is gone, with the rules of
// EndOrphans. It appends what it did to evidence and returns. A tree whose
// application still runs is left alone, so after a normal shutdown, or while
// the application hangs, nothing is ended.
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

	// The cleanup is bounded, so the watcher never outlives its purpose.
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
