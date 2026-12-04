package acpclient

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// configureCodexProcess uses the adapter's documented CODEX_PATH hook to
// select a private launcher. The launcher applies startup configuration before
// app-server starts, not after a thread is created.
func configureCodexProcess(name, nativePath string, env map[string]string, target *agent.CodexTelemetryTarget) (func() error, error) {
	_, cleanup, err := configureLeasedCodexProcess(name, nativePath, env, target)
	return cleanup, err
}

func configureLeasedCodexProcess(name, nativePath string, env map[string]string, target *agent.CodexTelemetryTarget) (*os.File, func() error, error) {
	if target == nil {
		return nil, func() error { return nil }, nil
	}
	if name != "Codex" || !filepath.IsAbs(nativePath) || strings.ContainsAny(nativePath, "\r\n\x00") {
		return nil, nil, errors.New("invalid Codex ACP launcher")
	}
	info, err := os.Stat(nativePath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return nil, nil, errors.New("Codex executable unavailable")
	}
	profile, lease, removeProfile, err := agent.StageLeasedCodexTelemetryProfile(target.Home, target.Config, target.Token)
	if err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp("", "ae-codex-acp-")
	if err != nil {
		return nil, nil, errors.Join(err, removeProfile())
	}
	var once sync.Once
	var cleanupErr error
	cleanup := func() error {
		once.Do(func() {
			cleanupErr = errors.Join(os.RemoveAll(dir), removeProfile())
		})
		return cleanupErr
	}
	launcher := filepath.Join(dir, "codex")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	script := "#!/bin/sh\nexec " + quote(nativePath) + " --profile " + quote(profile) + " \"$@\"\n"
	if err := os.WriteFile(launcher, []byte(script), 0700); err != nil {
		return nil, nil, errors.Join(err, cleanup())
	}
	env["CODEX_PATH"] = launcher
	env["CODEX_HOME"] = target.Home
	return lease, cleanup, nil
}
