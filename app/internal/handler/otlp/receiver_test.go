package otlp

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
)

type testSink struct {
	signal Signal
	err    error
}

func (s *testSink) Admit(_ context.Context, signal Signal, _ proto.Message) error {
	s.signal = signal
	return s.err
}

func TestReceiverAdmission(t *testing.T) {
	for _, tc := range []struct {
		name   string
		path   string
		token  string
		body   string
		fail   bool
		want   int
		signal Signal
	}{
		{"trace", "/v1/traces", "secret", "", false, 200, SignalTraces},
		{"logs", "/v1/logs", "secret", "", false, 200, SignalLogs},
		{"metrics", "/v1/metrics", "secret", "", false, 200, SignalMetrics},
		{"unauthorized", "/v1/traces", "wrong", "", false, 401, ""},
		{"malformed", "/v1/traces", "secret", "\xff", false, 400, ""},
		{"oversize", "/v1/traces", "secret", strings.Repeat("x", (2<<20)+1), false, 413, ""},
		{"backpressure", "/v1/traces", "secret", "", true, 503, SignalTraces},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := &testSink{}
			if tc.fail {
				sink.err = errors.New("queue full")
			}
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+tc.token)
			req.Header.Set("Content-Type", "application/x-protobuf")
			w := httptest.NewRecorder()
			handler(sink, "secret", &counters{}).ServeHTTP(w, req)
			if w.Code != tc.want || sink.signal != tc.signal {
				t.Fatalf("status=%d signal=%s", w.Code, sink.signal)
			}
		})
	}
}

func TestReceiverGzip(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		bad  bool
		want int
	}{
		{"valid", "", false, 200},
		{"malformed", "", true, 400},
		{"expanded oversize", strings.Repeat("x", (2<<20)+1), false, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if tc.bad {
				buf.WriteString("not gzip")
			} else {
				z := gzip.NewWriter(&buf)
				if _, err := z.Write([]byte(tc.body)); err != nil {
					t.Fatal(err)
				}
				if err := z.Close(); err != nil {
					t.Fatal(err)
				}
			}
			sink := &testSink{}
			stats := &counters{}
			req := httptest.NewRequest(http.MethodPost, "/v1/traces", &buf)
			req.Header.Set("Authorization", "Bearer secret")
			req.Header.Set("Content-Type", "application/x-protobuf")
			req.Header.Set("Content-Encoding", "gzip")
			w := httptest.NewRecorder()
			handler(sink, "secret", stats).ServeHTTP(w, req)
			if w.Code != tc.want || (sink.signal == SignalTraces) != (tc.want == 200) {
				t.Fatalf("status=%d signal=%s", w.Code, sink.signal)
			}
			if tc.want == 413 && stats.tooLarge.Load() != 1 {
				t.Fatal("missing oversize diagnostic")
			}
		})
	}
}

// Claude Code sends the percent-encoded bearer value of OTEL_EXPORTER_OTLP_HEADERS
// as written; an exporter that decodes it sends the plain form. Both carry the
// secret and are admitted, and nothing else is.
func TestReceiverAcceptsBothBearerForms(t *testing.T) {
	for _, tc := range []struct {
		name, header string
		want         int
	}{
		{"plain", "Bearer secret", 200},
		{"percent encoded", "Bearer%20secret", 200},
		{"wrong secret, encoded", "Bearer%20wrong", 401},
		{"wrong secret, plain", "Bearer wrong", 401},
		{"no credential", "", 401},
		{"scheme only", "Bearer%20", 401},
		{"other scheme", "Basic%20secret", 401},
		{"extra suffix", "Bearer%20secret ", 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := &testSink{}
			stats := &counters{}
			req := httptest.NewRequest(http.MethodPost, "/v1/logs", strings.NewReader(""))
			req.Header.Set("Authorization", tc.header)
			req.Header.Set("Content-Type", "application/x-protobuf")
			w := httptest.NewRecorder()
			handler(sink, "secret", stats).ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d", w.Code, tc.want)
			}
			if (tc.want == 401) != (stats.unauthorized.Load() == 1) {
				t.Fatalf("unauthorized counter = %d for status %d", stats.unauthorized.Load(), w.Code)
			}
		})
	}
}
