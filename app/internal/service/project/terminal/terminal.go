// Package terminal owns a single manually opened local PTY. It does not
// launch harnesses, retain transcripts, or participate in agent execution.
package terminal

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"
	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

const (
	maxOutput = 256 * 1024
	maxInput  = 64 * 1024
)

type Output struct {
	Data      string `json:"data"`
	Truncated bool   `json:"truncated"`
	Ended     bool   `json:"ended"`
	ExitCode  int    `json:"exit_code"`
}

type Manager struct {
	mu     sync.Mutex
	active *session
	closed bool
}

type session struct {
	id        string
	master    *os.File
	cmd       *exec.Cmd
	tree      *agent.ProcessTree
	done      chan struct{}
	stopOnce  sync.Once
	mu        sync.Mutex
	output    bytes.Buffer
	truncated bool
	ended     bool
	exitCode  int
}

func dimensions(cols, rows int) (*pty.Winsize, error) {
	if cols < 2 || cols > 500 || rows < 2 || rows > 300 {
		return nil, errors.New("invalid terminal dimensions")
	}
	return &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}, nil
}

func shell(directory string) (*exec.Cmd, error) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("/bin/zsh", "-f", "-i")
	case "linux":
		cmd = exec.Command("/bin/bash", "--noprofile", "--norc", "-i")
	default:
		return nil, errors.New("integrated terminal is supported on macOS and Linux")
	}
	cmd.Dir = directory
	// Do not source personal shell initialization files or launch an agent.
	// Retain the desktop's environment and ensure standard local tools can be found.
	env := make([]string, 0, len(os.Environ())+3)
	path := os.Getenv("PATH")
	if path != "" {
		path += string(os.PathListSeparator)
	}
	path += "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "TERM=") || strings.HasPrefix(entry, "COLORTERM=") || strings.HasPrefix(entry, "PATH=") {
			continue
		}
		env = append(env, entry)
	}
	cmd.Env = append(env, "TERM=xterm-256color", "COLORTERM=truecolor", "PATH="+path)
	return cmd, nil
}

func (m *Manager) Start(directory string, cols, rows int) (string, error) {
	size, err := dimensions(cols, rows)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", errors.New("terminal runtime is closed")
	}
	if m.active != nil {
		return "", errors.New("close the existing terminal before starting another")
	}
	cmd, err := shell(directory)
	if err != nil {
		return "", err
	}
	master, err := pty.StartWithSize(cmd, size)
	if err != nil {
		return "", err
	}
	// Track the shell's descendants so closing the terminal also ends background
	// jobs ("cmd &"), which a terminal hangup does not reach, and so a crashed
	// app's process watcher can find them.
	s := &session{id: uuid.NewString(), master: master, cmd: cmd, tree: agent.TrackProcess(cmd.Process.Pid), done: make(chan struct{}), exitCode: -1}
	m.active = s
	go s.read()
	return s.id, nil
}

func (s *session) read() {
	defer close(s.done)
	defer s.master.Close()
	buf := make([]byte, 8192)
	for {
		n, err := s.master.Read(buf)
		if n > 0 {
			s.mu.Lock()
			if excess := s.output.Len() + n - maxOutput; excess > 0 {
				s.output.Next(excess)
				s.truncated = true
			}
			_, _ = s.output.Write(buf[:n])
			s.mu.Unlock()
		}
		if err != nil {
			break
		}
	}
	err := s.cmd.Wait()
	s.mu.Lock()
	s.ended = true
	if s.cmd.ProcessState != nil {
		s.exitCode = s.cmd.ProcessState.ExitCode()
	} else if err == nil {
		s.exitCode = 0
	}
	s.mu.Unlock()
}

func (m *Manager) get(id string) (*session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" || m.active == nil || m.active.id != id {
		return nil, errors.New("terminal session is unavailable")
	}
	return m.active, nil
}

func (m *Manager) Read(id string) (Output, error) {
	s, err := m.get(id)
	if err != nil {
		return Output{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	result := Output{Data: base64.StdEncoding.EncodeToString(s.output.Bytes()), Truncated: s.truncated, Ended: s.ended, ExitCode: s.exitCode}
	s.output.Reset()
	s.truncated = false
	return result, nil
}

func (m *Manager) Write(id, input string) error {
	if len(input) > maxInput {
		return errors.New("terminal input exceeds the per-call limit")
	}
	s, err := m.get(id)
	if err != nil {
		return err
	}
	n, err := io.WriteString(s.master, input)
	if err == nil && n != len(input) {
		return io.ErrShortWrite
	}
	return err
}

func (m *Manager) Resize(id string, cols, rows int) error {
	size, err := dimensions(cols, rows)
	if err != nil {
		return err
	}
	s, err := m.get(id)
	if err != nil {
		return err
	}
	return pty.Setsize(s.master, size)
}

func (s *session) stop() {
	s.stopOnce.Do(func() {
		// Closing the controlling PTY hangs up only the foreground job. Record
		// the shell's descendants first, then kill and reap the shell, then end
		// what it left behind, background jobs included. A job the Owner moved
		// to its own session or process group on purpose is not managed.
		s.tree.Remember()
		_ = s.master.Close()
		_ = s.cmd.Process.Kill()
		s.tree.End()
	})
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
	}
}

func (m *Manager) Stop(id string) error {
	m.mu.Lock()
	s := m.active
	if s == nil || id == "" || s.id != id {
		m.mu.Unlock()
		return nil // idempotent; cannot stop a different terminal
	}
	m.active = nil
	m.mu.Unlock()
	// Stopping can wait on the shell and its jobs, so do not hold the manager.
	s.stop()
	return nil
}

func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	s := m.active
	m.active = nil
	m.mu.Unlock()
	if s != nil {
		s.stop()
	}
}
