// Package otlp receives authenticated, local OTLP/HTTP exports.
package otlp

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	logs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	metrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	traces "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"
)

type Signal string

const (
	SignalTraces  Signal = "TRACES"
	SignalLogs    Signal = "LOGS"
	SignalMetrics Signal = "METRICS"
)

// Sink must synchronously validate and admit the request into a bounded queue.
// It must not perform database I/O or retain unsanitized payloads.
// An error means no admission occurred; the sender may retry.
type Sink interface {
	Admit(context.Context, Signal, proto.Message) error
}

type Receiver struct {
	server   *http.Server
	endpoint string
	token    string
	done     chan error
	stats    *counters
}

// Stats counts requests refused before reaching the sink, by reason.
type Stats struct {
	Unauthorized, Malformed, TooLarge, Busy, UnsupportedMedia, Unavailable uint64
}

type counters struct {
	unauthorized, malformed, tooLarge, busy, unsupported, unavailable atomic.Uint64
}

func (r *Receiver) Stats() Stats {
	return Stats{
		Unauthorized:     r.stats.unauthorized.Load(),
		Malformed:        r.stats.malformed.Load(),
		TooLarge:         r.stats.tooLarge.Load(),
		Busy:             r.stats.busy.Load(),
		UnsupportedMedia: r.stats.unsupported.Load(),
		Unavailable:      r.stats.unavailable.Load(),
	}
}

func Start(sink Sink) (*Receiver, error) {
	if sink == nil {
		return nil, errors.New("OTLP sink required")
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	r := &Receiver{
		endpoint: "http://" + listener.Addr().String(),
		token:    hex.EncodeToString(secret[:]),
		done:     make(chan error, 1),
		stats:    &counters{},
	}
	r.server = &http.Server{
		Handler:           handler(sink, r.token, r.stats),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8192,
	}
	go func() {
		err := r.server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		r.done <- err
		close(r.done)
	}()
	return r, nil
}

func (r *Receiver) Endpoint() string { return r.endpoint }

// Token is a process-local credential. Never log or persist it.
func (r *Receiver) Token() string { return r.token }

func (r *Receiver) Close(ctx context.Context) error {
	if err := r.server.Shutdown(ctx); err != nil {
		return errors.Join(err, r.server.Close())
	}
	return <-r.done
}

// authorized accepts the bearer credential in the two forms an exporter sends
// it. The app puts it in OTEL_EXPORTER_OTLP_HEADERS with the space encoded as
// %20, because that variable's entries are split on spaces; an exporter that
// decodes the value sends "Bearer <token>", and Claude Code 2.1.332 sends it
// as written, "Bearer%20<token>". Refusing the second form refused every
// export of that CLI. Both forms carry the same secret and are compared in
// constant time.
func authorized(header, token string) bool {
	plain := subtle.ConstantTimeCompare([]byte(header), []byte("Bearer "+token))
	encoded := subtle.ConstantTimeCompare([]byte(header), []byte("Bearer%20"+token))
	return plain|encoded == 1
}

func handler(sink Sink, token string, stats *counters) http.Handler {
	// Bound simultaneous decoding as well as individual request size.
	slots := make(chan struct{}, 4)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r.Header.Get("Authorization"), token) {
			stats.unauthorized.Add(1)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var (
			signal   Signal
			request  proto.Message
			response proto.Message
		)
		switch r.URL.Path {
		case "/v1/traces":
			signal = SignalTraces
			request = &traces.ExportTraceServiceRequest{}
			response = &traces.ExportTraceServiceResponse{}
		case "/v1/logs":
			signal = SignalLogs
			request = &logs.ExportLogsServiceRequest{}
			response = &logs.ExportLogsServiceResponse{}
		case "/v1/metrics":
			signal = SignalMetrics
			request = &metrics.ExportMetricsServiceRequest{}
			response = &metrics.ExportMetricsServiceResponse{}
		default:
			http.NotFound(w, r)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/x-protobuf" ||
			(r.Header.Get("Content-Encoding") != "" && r.Header.Get("Content-Encoding") != "identity" && r.Header.Get("Content-Encoding") != "gzip") {
			stats.unsupported.Add(1)
			http.Error(w, "unsupported encoding", http.StatusUnsupportedMediaType)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			stats.busy.Add(1)
			w.Header().Set("Retry-After", "1")
			http.Error(w, "receiver busy", http.StatusServiceUnavailable)
			return
		}
		const maxBody = 2 << 20
		wire := http.MaxBytesReader(w, r.Body, maxBody)
		var reader io.Reader = wire
		if r.Header.Get("Content-Encoding") == "gzip" {
			z, err := gzip.NewReader(wire)
			if err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					stats.tooLarge.Add(1)
					http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
					return
				}
				stats.malformed.Add(1)
				http.Error(w, "invalid gzip", http.StatusBadRequest)
				return
			}
			defer z.Close()
			reader = z
		}
		body, err := io.ReadAll(io.LimitReader(reader, maxBody+1))
		if len(body) > maxBody {
			stats.tooLarge.Add(1)
			http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
			return
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				stats.tooLarge.Add(1)
				http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
				return
			}
			stats.malformed.Add(1)
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		if err := (proto.UnmarshalOptions{RecursionLimit: 64, DiscardUnknown: true}).Unmarshal(body, request); err != nil {
			stats.malformed.Add(1)
			http.Error(w, "invalid protobuf", http.StatusBadRequest)
			return
		}
		if err := sink.Admit(r.Context(), signal, request); err != nil {
			stats.unavailable.Add(1)
			w.Header().Set("Retry-After", "1")
			http.Error(w, "ingestion unavailable", http.StatusServiceUnavailable)
			return
		}
		encoded, err := proto.Marshal(response)
		if err != nil {
			http.Error(w, "response unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
		_, _ = w.Write(encoded)
	})
}
