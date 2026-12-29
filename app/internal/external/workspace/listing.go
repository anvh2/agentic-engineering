package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// listingWaitDelay bounds the wait for output a killed git's children still
// hold open.
const listingWaitDelay = time.Second

// The functions below read one checkout for a command that runs in the
// caller's own shell (antra repo). Each runs git in a process group of its
// own, so that a timeout or cancellation also ends what git started, such as a
// clean filter, and nothing is left behind.

// WorkTree returns the root of the work tree that holds dir. Unlike
// InspectCheckout it names the worktree itself, not the repository that owns
// its common Git directory.
func WorkTree(ctx context.Context, dir string) (string, error) {
	out := &cappedBuffer{limit: MaxPatchBytes}
	err := runGroup(ctx, callerEnv(), out, "-C", dir, "rev-parse", "--show-toplevel")
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoWorkTree, err)
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

// WorkTreeStatus reads the branch and HEAD of the work tree at root and calls
// each with every changed path, excluding runtime worktrees kept below it. The
// output is read as it arrives, so no size or count cuts it: the caller counts
// and keeps what it needs. The report has no entries of its own.
func WorkTreeStatus(ctx context.Context, root string, each func(StatusEntry)) (StatusReport, error) {
	report := StatusReport{}
	reader := statusReader{report: &report, each: each}
	err := runGroup(ctx, callerEnv(), &recordWriter{each: reader.record}, "-C", root, "status", "--porcelain=v2", "-z", "--branch",
		"--untracked-files=all", "--ignore-submodules=dirty", "--", ".", ":(exclude,top,glob).worktrees/**")
	if ctx.Err() != nil {
		return StatusReport{}, ctx.Err()
	}
	if err != nil {
		return StatusReport{}, fmt.Errorf("inspect checkout status: %w", err)
	}
	return report, nil
}

// ListFiles calls each with every tracked and every untracked, not ignored
// path of the work tree at root, slash-separated, as git prints them: in no
// single order, and an unmerged path once for each of its stages. It reads the
// index and the directory, so a path may no longer exist.
func ListFiles(ctx context.Context, root string, each func(string)) error {
	err := runGroup(ctx, callerEnv(), &recordWriter{each: each}, "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard",
		"--", ".", ":(exclude,top,glob).worktrees/**")
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("list checkout files: %w", err)
	}
	return nil
}

// recordWriter calls each with every NUL-terminated record written to it,
// however the records are split across writes.
type recordWriter struct {
	pending []byte
	each    func(string)
}

func (w *recordWriter) Write(p []byte) (int, error) {
	written := len(p)
	for {
		end := bytes.IndexByte(p, 0)
		if end < 0 {
			w.pending = append(w.pending, p...)
			return written, nil
		}
		w.each(string(append(w.pending, p[:end]...)))
		w.pending = w.pending[:0]
		p = p[end+1:]
	}
}

func runGroup(ctx context.Context, env map[string]string, stdout io.Writer, args ...string) error {
	cmd := gitCommand(ctx, env, args)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = listingWaitDelay
	stderr := &cappedBuffer{limit: maxStderrBytes, truncate: true}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	if cmd.Process != nil {
		// What git left in its group ends with it. An empty group answers
		// ESRCH, so there is nothing to report.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("git: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
