package agent

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

var inheritedEnv = map[string]bool{
	"HOME": true, "USER": true, "LOGNAME": true, "SHELL": true, "TMPDIR": true,
	"TERM": true, "TZ": true, "LANG": true, "SSH_AUTH_SOCK": true,
}

func CleanEnv(extra map[string]string) []string {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, ok := strings.Cut(kv, "=")
		if ok && (inheritedEnv[k] || strings.HasPrefix(k, "LC_")) {
			env[k] = v
		}
	}
	env["PATH"] = ResolvedPATH()
	env["GIT_NO_REPLACE_OBJECTS"] = "1"
	for k, v := range extra {
		env[k] = v
	}
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	return out
}

func ResolvedPATH() string {
	home, homeErr := os.UserHomeDir()
	candidates := append(filepath.SplitList(os.Getenv("PATH")),
		"/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/local/bin",
		"/usr/bin", "/bin", "/usr/sbin", "/sbin")
	if homeErr == nil {
		candidates = append(candidates, filepath.Join(home, ".local", "bin"), filepath.Join(home, "go", "bin"))
	}
	seen := map[string]bool{}
	var out []string
	for _, d := range candidates {
		if d == "" || seen[d] || !filepath.IsAbs(d) {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return strings.Join(out, string(os.PathListSeparator))
}

// LookPath finds a tool the application runs itself (gh, git) in the
// directories of ResolvedPATH. A macOS application opened from Finder starts
// with launchd's short PATH, so exec.LookPath alone misses Homebrew tools.
func LookPath(name string) (string, error) {
	for _, dir := range filepath.SplitList(ResolvedPATH()) {
		candidate := filepath.Join(dir, name)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s was not found in %s", name, ResolvedPATH())
}

type ProcessSpec struct {
	Path       string
	Args       []string
	Env        []string
	Dir        string
	LeaseFiles []*os.File
	Stdin      []byte
	HoldStdin  <-chan struct{}
	OnLine     func(line []byte)
	Finished   func() bool
	OnStart    func()
	Grace      time.Duration
	// SweepGroup kills what is left of the process group once the process has
	// ended, without reading the process table. It is for one-shot tools, which
	// have no reason to leave anything behind.
	SweepGroup bool
}

type ProcessResult struct {
	ExitCode    int
	Interrupted bool
	StderrTail  string
}

const (
	DefaultGrace    = 10 * time.Second
	MaxLineBytes    = 32 << 20
	StderrTailBytes = 16 << 10
)

var ErrLineTooLong = errors.New("native event exceeds maximum line size")

var ErrNotStarted = errors.New("native process did not start")

func RunProcess(ctx context.Context, spec ProcessSpec) (ProcessResult, error) {
	if err := NativeLaunchAllowed(); err != nil {
		return ProcessResult{}, errors.Join(ErrNotStarted, err)
	}
	if err := ctx.Err(); err != nil {
		return ProcessResult{Interrupted: true}, err
	}
	if !filepath.IsAbs(spec.Path) {
		return ProcessResult{}, errors.New("native binary path must be absolute")
	}
	cmd := exec.Command(spec.Path, spec.Args...)
	cmd.Env = spec.Env
	cmd.Dir = spec.Dir
	cmd.ExtraFiles = spec.LeaseFiles
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var held io.WriteCloser
	if spec.HoldStdin != nil {
		pipe, err := cmd.StdinPipe()
		if err != nil {
			return ProcessResult{}, err
		}
		held = pipe
	} else if spec.Stdin != nil {
		cmd.Stdin = strings.NewReader(string(spec.Stdin))
	}
	tail := &tailBuffer{max: StderrTailBytes}
	cmd.Stderr = tail
	process, err := startProcess(cmd)
	if err != nil {
		return ProcessResult{}, fmt.Errorf("%w: %w", ErrNotStarted, err)
	}

	grace := spec.Grace
	if grace <= 0 {
		grace = DefaultGrace
	}
	var (
		stopErr     error
		interrupted bool
	)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-process.exited:
		case <-ctx.Done():
			interrupted = true
			stopErr = process.stop(grace)
		}
	}()

	inputDone := make(chan struct{})
	var inputErr error
	if held == nil {
		close(inputDone)
	} else {
		go func() {
			defer close(inputDone)
			if _, err := held.Write(spec.Stdin); err != nil {
				inputErr = fmt.Errorf("write held standard input: %w", err)
			} else {
				select {
				case <-spec.HoldStdin:
				case <-process.exited:
				case <-ctx.Done():
				}
			}
			if err := held.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
				inputErr = errors.Join(inputErr, fmt.Errorf("close held standard input: %w", err))
			}
		}()
	}

	if spec.OnStart != nil {
		spec.OnStart()
	}
	onLine := spec.OnLine
	if spec.Finished != nil {
		finished := false
		onLine = func(line []byte) {
			if spec.OnLine != nil {
				spec.OnLine(line)
			}
			before := finished
			if finished = spec.Finished(); finished && !before {
				process.tree.Remember()
			}
		}
	}
	readErr := readLines(process.stdout, onLine)
	if readErr != nil {
		readErr = errors.Join(readErr, stopProducer(process))
	}
	waitErr := process.wait()
	<-stopped
	<-inputDone
	if spec.SweepGroup {
		// An empty group answers ESRCH, or EPERM for one that only holds a
		// process not reaped yet: there is nothing left to end either way.
		_ = signalProcessGroup(cmd.Process.Pid, syscall.SIGKILL)
	}
	if inputErr != nil && !errors.Is(inputErr, syscall.EPIPE) {
		readErr = errors.Join(readErr, inputErr)
	}

	res := ProcessResult{
		ExitCode:    cmd.ProcessState.ExitCode(),
		StderrTail:  tail.String(),
		Interrupted: interrupted,
	}
	return res, errors.Join(readErr, stopErr, waitErr)
}

func signalProcessGroup(pgid int, signal syscall.Signal) error {
	if err := syscall.Kill(-pgid, signal); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("signal process group with %s: %w", signal, err)
	}
	return nil
}

func readLines(r io.Reader, onLine func([]byte)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), MaxLineBytes)
	for sc.Scan() {
		if onLine != nil {
			onLine(sc.Bytes())
		}
	}
	if errors.Is(sc.Err(), bufio.ErrTooLong) {
		return ErrLineTooLong
	}
	return sc.Err()
}

type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.max; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

func stopProducer(process *nativeProcess) error {
	var failures []error
	if err := process.kill(); err != nil {
		failures = append(failures, fmt.Errorf("kill process after stdout failure: %w", err))
	}
	if _, err := io.Copy(io.Discard, process.stdout); err != nil {
		failures = append(failures, fmt.Errorf("drain stdout after stream failure: %w", err))
	}
	return errors.Join(failures...)
}
