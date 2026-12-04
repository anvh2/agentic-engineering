// Package verification holds the offline verification executor. It is not wired
// into production until an isolation backend and command policy are approved.
package verification

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Command is an exact, owner-approved executable and argument vector.
type Command struct {
	Path string   `json:"path"`
	Args []string `json:"args"`
}

type Request struct {
	Worktree    string
	Snapshot    string
	Command     Command
	Approved    []Command
	EvidenceDir string
	Timeout     time.Duration
	OutputLimit int
}

type Evidence struct {
	SnapshotBefore  string        `json:"snapshot_before"`
	SnapshotAfter   string        `json:"snapshot_after"`
	Command         Command       `json:"command"`
	Worktree        string        `json:"worktree"`
	Toolchain       string        `json:"toolchain"`
	ToolchainSHA256 string        `json:"toolchain_sha256"`
	ExitCode        int           `json:"exit_code"`
	TimedOut        bool          `json:"timed_out"`
	Duration        time.Duration `json:"duration"`
	Output          string        `json:"output"`
	OutputTruncated bool          `json:"output_truncated"`
	OutputSHA256    string        `json:"output_sha256"`
	EvidenceRef     string        `json:"-"`
}

// Runner makes deterministic AgentMock scenarios possible without a process.
type Runner interface {
	Run(context.Context, Request) (Evidence, error)
}

type Local struct{}

func (Local) Run(ctx context.Context, r Request) (Evidence, error) {
	if !filepath.IsAbs(r.Worktree) || !filepath.IsAbs(r.Command.Path) || r.Timeout <= 0 || r.OutputLimit <= 0 || r.OutputLimit > 1<<20 {
		return Evidence{}, errors.New("invalid verification request")
	}
	approved := slices.ContainsFunc(r.Approved, func(c Command) bool {
		return c.Path == r.Command.Path && slices.Equal(c.Args, r.Command.Args)
	})
	if !approved {
		return Evidence{}, errors.New("command is not owner approved")
	}
	for _, arg := range r.Command.Args {
		if strings.ContainsRune(arg, 0) {
			return Evidence{}, errors.New("invalid command argument")
		}
	}
	before, err := head(ctx, r.Worktree)
	if err != nil {
		return Evidence{}, err
	}
	if before != r.Snapshot {
		return Evidence{}, fmt.Errorf("snapshot changed before verification: %s", before)
	}
	toolchainSHA, err := fileSHA256(r.Command.Path)
	if err != nil {
		return Evidence{}, fmt.Errorf("identify toolchain: %w", err)
	}
	start := time.Now()
	runCtx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	cmd := exec.Command(r.Command.Path, r.Command.Args...)
	cmd.Dir = r.Worktree
	cmd.Env = []string{"PATH=/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin", "HOME=" + r.Worktree, "TMPDIR=" + os.TempDir(), "GIT_TERMINAL_PROMPT=0", "GOPROXY=off", "GOSUMDB=off"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	output := boundedWriter{limit: r.OutputLimit, hash: sha256.New()}
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		return Evidence{}, err
	}
	done := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-runCtx.Done():
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		case <-done:
		}
	}()
	waitErr := cmd.Wait()
	close(done)
	<-watcherDone
	postCtx, postCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer postCancel()
	after, headErr := head(postCtx, r.Worktree)
	e := Evidence{SnapshotBefore: before, SnapshotAfter: after, Command: r.Command, Worktree: r.Worktree,
		Toolchain: r.Command.Path, ToolchainSHA256: toolchainSHA, ExitCode: cmd.ProcessState.ExitCode(), TimedOut: errors.Is(runCtx.Err(), context.DeadlineExceeded),
		Duration: time.Since(start), Output: output.String(), OutputTruncated: output.Truncated(),
		OutputSHA256: hex.EncodeToString(output.Sum())}
	if headErr != nil {
		return e, headErr
	}
	ref, err := persist(r.EvidenceDir, e)
	if err != nil {
		return e, err
	}
	e.EvidenceRef = ref
	if after != before {
		return e, errors.New("snapshot changed during verification")
	}
	var exitErr *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exitErr) {
		return e, waitErr
	}
	return e, nil
}

func head(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/git", "-C", dir, "rev-parse", "--show-toplevel", "HEAD")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "GIT_TERMINAL_PROMPT=0"}
	b, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("read worktree HEAD: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 {
		return "", errors.New("unexpected worktree identity")
	}
	root, err := filepath.EvalSymlinks(lines[0])
	if err != nil {
		return "", err
	}
	requested, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	if root != requested {
		return "", errors.New("verification directory is not the worktree root")
	}
	return lines[1], nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func persist(dir string, e Evidence) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", errors.New("evidence directory must be absolute")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	b, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	name := filepath.Join(dir, hex.EncodeToString(h[:])+".json")
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return name, nil
	}
	if err != nil {
		return "", err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return name, nil
}

type boundedWriter struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	hash      hash.Hash
	limit     int
	truncated bool
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, _ = w.hash.Write(p)
	n := len(p)
	if available := w.limit - w.buf.Len(); available > 0 {
		if len(p) > available {
			p = p[:available]
		}
		_, _ = w.buf.Write(p)
	}
	if n > len(p) || w.buf.Len() >= w.limit {
		w.truncated = true
	}
	return n, nil
}
func (w *boundedWriter) String() string  { w.mu.Lock(); defer w.mu.Unlock(); return w.buf.String() }
func (w *boundedWriter) Truncated() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.truncated }
func (w *boundedWriter) Sum() []byte     { w.mu.Lock(); defer w.mu.Unlock(); return w.hash.Sum(nil) }
