package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// maxPathProbeBytes bounds what a shell may print while its PATH is probed.
const maxPathProbeBytes = 64 << 10

// HarnessSearchPath is the PATH a harness's own commands resolve tools with.
//
// Claude Code runs commands with the environment it was started with, so the
// application's resolved PATH is what its commands see. Codex runs commands
// through a login shell, and on macOS a login shell rebuilds PATH from
// /etc/paths and /etc/paths.d (path_helper), which places system entries such
// as /usr/local/go/bin ahead of Homebrew. Checking only the application PATH
// therefore approves an environment the reviewer never gets (AEP-07: Go 1.20.2
// shadowed the toolchain go.mod requires).
//
// The login-shell behaviour is inferred from one observed run plus a
// deterministic reproduction, not from Codex documentation. It is isolated here
// so that it can be corrected in one place. When the shell cannot be probed the
// path is empty and the reason is returned: the application PATH is never
// offered as a stand-in, because it is exactly the environment this probe exists
// to distrust.
func HarnessSearchPath(ctx context.Context, kind Kind, timeout time.Duration) (path string, probeErr error) {
	base := ResolvedPATH()
	if kind != Codex {
		return base, nil
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	if !filepath.IsAbs(shell) {
		return "", fmt.Errorf("login shell %q is not an absolute path", shell)
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, shell, "-lc", `printf %s "$PATH"`)
	cmd.Env = CleanEnv(map[string]string{"PATH": base})
	var out limitedBuffer
	cmd.Stdout = &out
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if out.overflow {
		return "", errors.New("login shell PATH output exceeded limit")
	}
	if runErr != nil {
		return "", fmt.Errorf("probe login shell PATH: %w", runErr)
	}
	if resolved := strings.TrimSpace(out.String()); resolved != "" {
		return resolved, nil
	}
	return "", errors.New("login shell printed an empty PATH")
}

// limitedBuffer deliberately does not embed bytes.Buffer: its promoted
// ReadFrom would let io.Copy bypass Write and the limit.
type limitedBuffer struct {
	buf      bytes.Buffer
	overflow bool
}

func (b *limitedBuffer) String() string { return b.buf.String() }

// Write retains at most maxPathProbeBytes and reports every byte as consumed,
// so the shell is never blocked or failed by output the probe discards.
func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := maxPathProbeBytes - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(len(p), room)])
	}
	if b.buf.Len() >= maxPathProbeBytes {
		b.overflow = true
	}
	return len(p), nil
}
