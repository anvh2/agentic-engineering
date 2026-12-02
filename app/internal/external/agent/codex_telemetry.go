package agent

import (
	"errors"
	"net/url"
	"strconv"
)

// CodexTelemetry describes a local forwarding endpoint. The forwarding
// transport must authenticate upstream requests without exposing credentials
// in Codex arguments. Do not supply the authenticated receiver directly.
type CodexTelemetry struct {
	Endpoint string
}

// Overrides builds native TOML configuration overrides for a managed process.
// The forwarding transport is intentionally separate from this adapter.
func (c CodexTelemetry) Overrides() ([]string, error) {
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("invalid local Codex telemetry endpoint")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New("invalid local Codex telemetry port")
	}
	args := []string{"-c", "otel.log_user_prompt=false"}
	for _, signal := range []struct {
		key  string
		path string
	}{
		{"exporter", "/v1/logs"},
		{"trace_exporter", "/v1/traces"},
		{"metrics_exporter", "/v1/metrics"},
	} {
		value := "otel." + signal.key + "={otlp-http={endpoint=" +
			strconv.Quote(c.Endpoint+signal.path) + ",protocol=\"binary\",headers={}}}"
		args = append(args, "-c", value)
	}
	return args, nil
}
