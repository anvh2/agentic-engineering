package otlp_test

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/handler/otlp"
	"google.golang.org/protobuf/proto"
)

type transportAcceptanceSink struct {
	count atomic.Int64
}

func (s *transportAcceptanceSink) Admit(context.Context, otlp.Signal, proto.Message) error {
	s.count.Add(1)
	return nil
}

func TestCodexAuthenticatedTransport(t *testing.T) {
	sink := &transportAcceptanceSink{}
	receiver, err := otlp.Start(sink)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := receiver.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	home := t.TempDir()
	cfg := agent.CodexTelemetry{Endpoint: receiver.Endpoint()}
	profile, cleanup, err := stageProfile(t, home, cfg, receiver.Token())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	})
	path := filepath.Join(home, profile+".config.toml")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Extract the staged header rather than using the receiver token directly.
	const prefix = "headers = { Authorization = \""
	var header string
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(line, prefix) {
			value := strings.TrimSuffix(strings.TrimPrefix(line, prefix), "\" }")
			if header != "" && value != header {
				t.Fatal("inconsistent exporter credentials")
			}
			header = value
		}
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	for _, route := range []string{"/v1/logs", "/v1/traces", "/v1/metrics"} {
		for _, tc := range []struct {
			header string
			status int
		}{
			{"", http.StatusUnauthorized},
			{"Bearer invalid", http.StatusUnauthorized},
			{header, http.StatusOK},
		} {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, receiver.Endpoint()+route, bytes.NewReader(nil))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/x-protobuf")
			req.Header.Set("Authorization", tc.header)
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tc.status {
				t.Fatalf("unexpected status for %s: %d", route, resp.StatusCode)
			}
		}
	}
	if sink.count.Load() != 3 {
		t.Fatal("unexpected number of admitted requests")
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("credential profile remains")
	}
}

// stageProfile stages a leased Codex profile and closes the lease when the test ends.
func stageProfile(t *testing.T, home string, cfg agent.CodexTelemetry, token string) (string, func() error, error) {
	t.Helper()
	name, lease, cleanup, err := agent.StageLeasedCodexTelemetryProfile(home, cfg, token)
	if lease != nil {
		t.Cleanup(func() { _ = lease.Close() })
	}
	return name, cleanup, err
}
