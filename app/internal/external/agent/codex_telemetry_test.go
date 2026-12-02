package agent

import (
	"strings"
	"testing"
)

func TestCodexTelemetryOverrides(t *testing.T) {
	cfg := CodexTelemetry{Endpoint: "http://127.0.0.1:4318"}
	args, err := cfg.Overrides()
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"otel.log_user_prompt=false", "otel.exporter=", "otel.trace_exporter=", "otel.metrics_exporter=", "/v1/logs", "/v1/traces", "/v1/metrics", "protocol=\"binary\""} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing override: %s", want)
		}
	}
	for _, endpoint := range []string{"https://example.com", "http://localhost:4318", "http://127.0.0.1:0", "http://127.0.0.1:4318/v1/logs"} {
		cfg.Endpoint = endpoint
		if _, err := cfg.Overrides(); err == nil {
			t.Fatal("accepted invalid endpoint")
		}
	}
}
