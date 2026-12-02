package agent

import (
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
)

// ClaudeTelemetry is an opt-in process-local export target. Credentials must
// never be serialized with a turn or included in command arguments.
type ClaudeTelemetry struct {
	Endpoint string
	Token    string
}

func (c ClaudeTelemetry) Environment() (map[string]string, error) {
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("invalid local Claude telemetry endpoint")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New("invalid local Claude telemetry port")
	}
	token, err := hex.DecodeString(c.Token)
	if err != nil || len(token) != 32 {
		return nil, errors.New("invalid Claude telemetry credential")
	}
	return map[string]string{
		"CLAUDE_CODE_ENABLE_TELEMETRY":   "1",
		"OTEL_EXPORTER_OTLP_ENDPOINT":    c.Endpoint,
		"OTEL_EXPORTER_OTLP_PROTOCOL":    "http/protobuf",
		"OTEL_EXPORTER_OTLP_HEADERS":     "Authorization=Bearer%20" + c.Token,
		"OTEL_EXPORTER_OTLP_COMPRESSION": "none",
		"OTEL_METRICS_EXPORTER":          "otlp",
		"OTEL_LOGS_EXPORTER":             "otlp",
		"OTEL_TRACES_EXPORTER":           "none",
		"OTEL_LOG_USER_PROMPTS":          "0",
		"OTEL_LOG_TOOL_DETAILS":          "0",
	}, nil
}
