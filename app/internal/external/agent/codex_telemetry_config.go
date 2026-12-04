package agent

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// WriteCodexTelemetryConfig stages authenticated exporter configuration in
// a private temporary directory. The caller owns cleanup and must explicitly
// arrange for Codex to load this configuration. This does not modify CODEX_HOME
// or any existing user configuration.
func WriteCodexTelemetryConfig(cfg CodexTelemetry, token string) (string, func() error, error) {
	decoded, err := hex.DecodeString(token)
	if err != nil || len(decoded) != 32 {
		return "", nil, errors.New("invalid Codex telemetry credential")
	}
	if _, err := cfg.Overrides(); err != nil {
		return "", nil, err
	}
	var body strings.Builder
	body.WriteString("[otel]\nlog_user_prompt = false\n")
	for _, signal := range []struct {
		key  string
		path string
	}{
		{"exporter", "/v1/logs"},
		{"trace_exporter", "/v1/traces"},
		{"metrics_exporter", "/v1/metrics"},
	} {
		body.WriteString("\n[otel." + signal.key + ".otlp-http]\n")
		body.WriteString("endpoint = " + strconv.Quote(cfg.Endpoint+signal.path) + "\n")
		body.WriteString("protocol = \"binary\"\n")
		body.WriteString("headers = { Authorization = " + strconv.Quote("Bearer "+token) + " }\n")
	}
	dir, err := os.MkdirTemp("", "ae-codex-otel-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() error { return os.RemoveAll(dir) }
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(body.String()), 0600); err != nil {
		return "", nil, errors.Join(err, cleanup())
	}
	return path, cleanup, nil
}

// StageCodexTelemetryProfile creates a unique user-level profile, not a
// replacement for config.toml. The caller must select the profile explicitly
// and remove it after the managed process exits. Existing profiles are never
// overwritten. The profile contains a short-lived receiver credential.
func StageCodexTelemetryProfile(home string, cfg CodexTelemetry, token string) (string, func() error, error) {
	name, _, cleanup, err := StageLeasedCodexTelemetryProfile(home, cfg, token)
	return name, cleanup, err
}

// StageLeasedCodexTelemetryProfile exposes the owned descriptor for inheritance
// by managed child processes. Cleanup remains the responsibility of the caller.
func StageLeasedCodexTelemetryProfile(home string, cfg CodexTelemetry, token string) (string, *os.File, func() error, error) {
	if !filepath.IsAbs(home) {
		return "", nil, nil, errors.New("Codex home must be absolute")
	}
	info, err := os.Lstat(home)
	if err != nil {
		return "", nil, nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0022 != 0 {
		return "", nil, nil, errors.New("Codex home must be a private writable directory")
	}
	staged, removeStaged, err := WriteCodexTelemetryConfig(cfg, token)
	if err != nil {
		return "", nil, nil, err
	}
	body, err := os.ReadFile(staged)
	err = errors.Join(err, removeStaged())
	if err != nil {
		return "", nil, nil, err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", nil, nil, err
	}
	name := "ae-otel-" + hex.EncodeToString(nonce[:])
	path := filepath.Join(home, name+".config.toml")
	lease, err := createProfileLease(home, name)
	if err != nil {
		return "", nil, nil, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", nil, nil, errors.Join(err, lease.close())
	}
	cleanup := func() error {
		return lease.removeProfile(path)
	}
	_, writeErr := file.Write(body)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return "", nil, nil, errors.Join(err, cleanup())
	}
	return name, lease.file, cleanup, nil
}
