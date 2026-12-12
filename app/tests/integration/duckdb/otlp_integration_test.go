//go:build duckdbintegration

package duckdb_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tracerapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/tracer/api"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracer"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"

	logs "go.opentelemetry.io/proto/otlp/collector/logs/v1"

	common "go.opentelemetry.io/proto/otlp/common/v1"

	logsdata "go.opentelemetry.io/proto/otlp/logs/v1"
)

// flakyStore fails the first N persistence attempts, as a full disk would.
type flakyStore struct {
	*duckdb.Store
	failures atomic.Int64
}

func (f *flakyStore) Ingest(ctx context.Context, b observability.Batch) error {
	if f.failures.Add(-1) >= 0 {
		return errors.New("disk full")
	}
	return f.Store.Ingest(ctx, b)
}

func TestProviderTelemetryPersistsThroughTheStoreAndLossReadsAsPartial(t *testing.T) {
	store, closeStore := reopen(t, filepath.Join(t.TempDir(), "observability.duckdb"))
	defer closeStore()
	flaky := &flakyStore{Store: store}
	recorder, err := tracing.New(flaky, tracing.Config{Retries: -1, FlushInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(context.Background()) }()
	ingestor, err := tracing.NewIngestor(recorder)
	if err != nil {
		t.Fatal(err)
	}
	attemptInfo := tracing.AttemptInfo{
		ProjectUID:   "p",
		IssueUID:     "i",
		ExecutionUID: "e",
		Attempt:      1,
		Name:         "Run",
	}
	attempt := recorder.Begin(attemptInfo)
	turn := attempt.Start(attempt.Root(), "AGENT", "agent.turn", observability.SourceAeRuntime, "turn:1", nil)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(attempt.Traceparent(turn), "-")
	traceID, spanID := mustHex(t, parts[1]), mustHex(t, parts[2])

	record := func(name, request string, at time.Time) *logs.ExportLogsServiceRequest {
		kv := func(k, v string) *common.KeyValue {
			return &common.KeyValue{
				Key:   k,
				Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: v}},
			}
		}
		return &logs.ExportLogsServiceRequest{
			ResourceLogs: []*logsdata.ResourceLogs{{
				ScopeLogs: []*logsdata.ScopeLogs{{
					LogRecords: []*logsdata.LogRecord{{
						TraceId:      traceID,
						SpanId:       spanID,
						TimeUnixNano: uint64(at.UnixNano()),
						Attributes:   []*common.KeyValue{kv("event.name", name), kv("request_id", request), kv("input_tokens", "7")},
					}},
				}},
			}},
		}
	}
	// First export hits a failing disk: the fragment is lost, not pending.
	flaky.failures.Store(1)
	if err := ingestor.IngestLogs(record("api_request", "req-1", time.Now())); err != nil {
		t.Fatal(err)
	}
	var incomplete *tracing.IncompleteError
	if err := recorder.Flush(t.Context()); !errors.As(err, &incomplete) || incomplete.Failed != 1 {
		t.Fatalf("flush must not claim persistence for a failed write: %v", err)
	}
	// The disk recovers; the next export persists and carries the loss marker.
	if err := ingestor.IngestLogs(record("api_request", "req-2", time.Now().Add(time.Millisecond))); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatalf("second window lost nothing: %v", err)
	}

	detail, err := store.GetTrace(t.Context(), "e", 1)
	if err != nil {
		t.Fatal(err)
	}
	var provider, marker int
	for _, e := range detail.Events {
		switch {
		case e.Name == "api_request" && e.Source == observability.SourceNativeHarness && e.Attributes["input_tokens"] == "7":
			provider++
		case e.Name == tracing.LossEventName:
			marker++
		}
	}
	if provider != 1 || marker != 1 || len(detail.Usage) != 0 {
		t.Fatalf("store must hold the surviving provider event and one loss marker, and no usage: provider=%d marker=%d usage=%d", provider, marker, len(detail.Usage))
	}
	view := tracer.New(store, nil).WithHealth(nil, nil)
	got, err := view.GetExecutionTrace(t.Context(), "i", 1)
	if err != nil || got.Attempt == nil {
		t.Fatalf("%v %+v", err, got)
	}
	if c := got.Attempt.Completeness; c.Status != tracerapi.CompletenessPartial || len(c.Reasons) == 0 {
		t.Fatalf("the Tracer must show a trace with a lost fragment as PARTIAL with a reason: %+v", c)
	}
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	out := make([]byte, len(s)/2)
	for i := range out {
		var b byte
		for _, c := range s[2*i : 2*i+2] {
			b <<= 4
			switch {
			case c >= '0' && c <= '9':
				b |= byte(c - '0')
			default:
				b |= byte(c-'a') + 10
			}
		}
		out[i] = b
	}
	return out
}

func TestProviderReplayBeyondRecentUIDWindowUsesDurableDedup(t *testing.T) {
	store, closeStore := reopen(t, filepath.Join(t.TempDir(), "replay.duckdb"))
	defer closeStore()
	recorder, err := tracing.New(store, tracing.Config{QueueSize: 2048, FlushInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(context.Background()) }()
	ingestor, err := tracing.NewIngestor(recorder)
	if err != nil {
		t.Fatal(err)
	}
	attemptInfo := tracing.AttemptInfo{
		ProjectUID:   "p",
		IssueUID:     "i",
		ExecutionUID: "long-replay",
		Attempt:      1,
		Name:         "Replay",
	}
	attempt := recorder.Begin(attemptInfo)
	turn := attempt.Start(attempt.Root(), "AGENT", "agent.turn", observability.SourceAeRuntime, "turn:1", nil)
	parts := strings.Split(attempt.Traceparent(turn), "-")
	traceID, spanID := mustHex(t, parts[1]), mustHex(t, parts[2])
	base := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	record := func(i int) *logs.ExportLogsServiceRequest {
		return &logs.ExportLogsServiceRequest{
			ResourceLogs: []*logsdata.ResourceLogs{{
				ScopeLogs: []*logsdata.ScopeLogs{{
					LogRecords: []*logsdata.LogRecord{{
						TraceId:      traceID,
						SpanId:       spanID,
						TimeUnixNano: uint64(base.Add(time.Duration(i) * time.Microsecond).UnixNano()),
						Attributes: []*common.KeyValue{{
							Key:   "event.name",
							Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: "api_request"}},
						}},
					}},
				}},
			}},
		}
	}
	for i := 0; i < 600; i++ {
		if err := ingestor.IngestLogs(record(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := ingestor.IngestLogs(record(0)); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	detail, err := store.GetTrace(t.Context(), "long-replay", 1)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range detail.Events {
		if event.Name == "api_request" {
			count++
		}
	}
	if count != 600 {
		t.Fatalf("durable replay dedup: got %d provider events, want 600", count)
	}
}

// Provider telemetry redelivered after the application restarted (new store
// connection, recorder and ingestor) must still be stored once: the durable
// boundary is the store's UID uniqueness, not any in-memory window.
func TestProviderReplayAfterRestartIsStoredOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "restart.duckdb")
	info := tracing.AttemptInfo{
		ProjectUID:   "p",
		IssueUID:     "i",
		ExecutionUID: "restart-replay",
		Attempt:      1,
		Name:         "Replay",
	}
	base := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	// The harness keeps the traceparent it was launched with, so a redelivery
	// carries the first process's trace and span IDs.
	var traceID, spanID []byte
	deliver := func(redelivered uint64, indexes ...int) {
		store, closeStore := reopen(t, path)
		defer closeStore()
		recorder, err := tracing.New(store, tracing.Config{QueueSize: 2048, FlushInterval: time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		ingestor, err := tracing.NewIngestor(recorder)
		if err != nil {
			t.Fatal(err)
		}
		attempt := recorder.Begin(info)
		turn := attempt.Start(attempt.Root(), "AGENT", "agent.turn", observability.SourceAeRuntime, "turn:1", nil)
		parts := strings.Split(attempt.Traceparent(turn), "-")
		if traceID == nil {
			traceID, spanID = mustHex(t, parts[1]), mustHex(t, parts[2])
		} else if parts[2] == hexOf(spanID) {
			t.Fatal("the restarted process was expected to derive a new span ID for the turn")
		}
		for _, i := range indexes {
			request := &logs.ExportLogsServiceRequest{
				ResourceLogs: []*logsdata.ResourceLogs{{
					ScopeLogs: []*logsdata.ScopeLogs{{
						LogRecords: []*logsdata.LogRecord{{
							TraceId:      traceID,
							SpanId:       spanID,
							TimeUnixNano: uint64(base.Add(time.Duration(i) * time.Microsecond).UnixNano()),
							Attributes: []*common.KeyValue{{
								Key:   "event.name",
								Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: "api_request"}},
							}},
						}},
					}},
				}},
			}
			if err := ingestor.IngestLogs(request); err != nil {
				t.Fatal(err)
			}
		}
		if err := recorder.Flush(t.Context()); err != nil {
			t.Fatal(err, recorder.Stats().LastError)
		}
		if s := recorder.Stats(); s.Failed != 0 || s.Dropped != 0 || s.ConflictingReplays != redelivered || (redelivered > 0) != (s.LastError != "") {
			t.Fatalf("a post-restart redelivery stays a visible anomaly, never loss or a duplicate: %+v", s)
		}
		if err := recorder.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	first := make([]int, 600)
	for i := range first {
		first[i] = i
	}
	deliver(0, first...)
	deliver(3, 0, 299, 599) // redelivered by the harness after a restart

	store, closeStore := reopen(t, path)
	defer closeStore()
	detail, err := store.GetTrace(t.Context(), "restart-replay", 1)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range detail.Events {
		if event.Name == "api_request" {
			count++
		}
	}
	if count != 600 {
		t.Fatalf("provider events after restart replay: got %d, want 600", count)
	}
}

func hexOf(b []byte) string { return fmt.Sprintf("%x", b) }
