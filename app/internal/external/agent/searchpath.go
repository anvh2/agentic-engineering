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

const maxPathProbeBytes = 64 << 10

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

type limitedBuffer struct {
	buf      bytes.Buffer
	overflow bool
}

func (b *limitedBuffer) String() string { return b.buf.String() }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := maxPathProbeBytes - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(len(p), room)])
	}
	if b.buf.Len() >= maxPathProbeBytes {
		b.overflow = true
	}
	return len(p), nil
}
