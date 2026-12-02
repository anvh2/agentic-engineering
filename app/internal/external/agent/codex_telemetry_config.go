package agent

import (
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
