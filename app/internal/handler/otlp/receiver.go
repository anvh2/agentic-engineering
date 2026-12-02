// Package otlp receives authenticated, local OTLP/HTTP exports.
package otlp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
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
	}
	r.server = &http.Server{
		Handler:           handler(sink, r.token),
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

func handler(sink Sink, token string) http.Handler {
	// Bound simultaneous decoding as well as individual request size.
	slots := make(chan struct{}, 4)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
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
			(r.Header.Get("Content-Encoding") != "" && r.Header.Get("Content-Encoding") != "identity") {
			http.Error(w, "unsupported encoding", http.StatusUnsupportedMediaType)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.Header().Set("Retry-After", "1")
			http.Error(w, "receiver busy", http.StatusServiceUnavailable)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		if err := (proto.UnmarshalOptions{RecursionLimit: 64, DiscardUnknown: true}).Unmarshal(body, request); err != nil {
			http.Error(w, "invalid protobuf", http.StatusBadRequest)
			return
		}
		if err := sink.Admit(r.Context(), signal, request); err != nil {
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
