package agent

import (
	"strings"
	"testing"
)

func TestClaudeTelemetryEnvironment(t *testing.T) {
	cfg := ClaudeTelemetry{
		Endpoint: "http://127.0.0.1:4318",
		Token:    strings.Repeat("ab", 32),
	}
	env, err := cfg.Environment()
	if err != nil {
		t.Fatal(err)
	}
	if env["OTEL_EXPORTER_OTLP_ENDPOINT"] != cfg.Endpoint ||
		env["OTEL_EXPORTER_OTLP_PROTOCOL"] != "http/protobuf" ||
		env["OTEL_LOG_USER_PROMPTS"] != "0" ||
		env["OTEL_TRACES_EXPORTER"] != "otlp" ||
		env["OTEL_LOG_TOOL_DETAILS"] != "0" ||
		env["OTEL_EXPORTER_OTLP_HEADERS"] != "Authorization=Bearer%20"+cfg.Token {
		t.Fatal("unexpected telemetry environment")
	}
	for _, endpoint := range []string{"https://example.com", "http://localhost:4318", "http://127.0.0.1:4318/v1/logs", "http://127.0.0.1:0"} {
		cfg.Endpoint = endpoint
		if _, err := cfg.Environment(); err == nil {
			t.Fatal("accepted invalid telemetry endpoint")
		}
	}
}
