package agent

import (
	"reflect"
	"testing"
)

func TestCodexTelemetryOverrides(t *testing.T) {
	for _, endpoint := range []string{"http://127.0.0.1:4318", "http://127.0.0.1:1", "http://127.0.0.1:65535"} {
		t.Run(endpoint, func(t *testing.T) {
			cfg := CodexTelemetry{Endpoint: endpoint}
			want := []string{
				"-c", "otel.log_user_prompt=false",
				"-c", "otel.exporter={otlp-http={endpoint=\"" + endpoint + "/v1/logs\",protocol=\"binary\",headers={}}}",
				"-c", "otel.trace_exporter={otlp-http={endpoint=\"" + endpoint + "/v1/traces\",protocol=\"binary\",headers={}}}",
				"-c", "otel.metrics_exporter={otlp-http={endpoint=\"" + endpoint + "/v1/metrics\",protocol=\"binary\",headers={}}}",
			}
			args, err := cfg.Overrides()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(args, want) {
				t.Fatalf("unexpected overrides: %q", args)
			}
			// Each invocation owns its argument slice.
			args[0] = "changed"
			again, err := cfg.Overrides()
			if err != nil || !reflect.DeepEqual(again, want) {
				t.Fatal("configuration changed between calls")
			}
		})
	}
}

func TestCodexTelemetryRejectsInvalidEndpoints(t *testing.T) {
	for _, tc := range []struct {
		name     string
		endpoint string
	}{
		{"empty", ""},
		{"remote", "http://example.com:4318"},
		{"https", "https://127.0.0.1:4318"},
		{"localhost", "http://localhost:4318"},
		{"ipv6", "http://[::1]:4318"},
		{"other loopback", "http://127.0.0.2:4318"},
		{"missing port", "http://127.0.0.1"},
		{"zero port", "http://127.0.0.1:0"},
		{"overflow port", "http://127.0.0.1:65536"},
		{"invalid port", "http://127.0.0.1:abc"},
		{"credentials", "http://user:secret@127.0.0.1:4318"},
		{"path", "http://127.0.0.1:4318/v1/logs"},
		{"query", "http://127.0.0.1:4318?token=secret"},
		{"empty query", "http://127.0.0.1:4318?"},
		{"fragment", "http://127.0.0.1:4318#secret"},
		{"newline", "http://127.0.0.1:4318\n"},
		{"host confusion", "http://127.0.0.1.example.com:4318"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := CodexTelemetry{Endpoint: tc.endpoint}
			args, err := cfg.Overrides()
			if err == nil || args != nil {
				t.Fatal("invalid endpoint must not produce overrides")
			}
		})
	}
}
