package observability_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/handler/otlp"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	logs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	metrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	traces "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	logsdata "go.opentelemetry.io/proto/otlp/logs/v1"
	metricsdata "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcev1 "go.opentelemetry.io/proto/otlp/resource/v1"
	tracedata "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

// memorySink stands in for the analytical store; it can be held shut.
type memorySink struct {
	mu      sync.Mutex
	batches []observability.Batch
	gate    chan struct{}
}

func (m *memorySink) Ingest(_ context.Context, b observability.Batch) error {
	if m.gate != nil {
		<-m.gate
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.batches = append(m.batches, b)
	return nil
}

func (m *memorySink) all() (spans []observability.Span, events []observability.Event, usage int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.batches {
		spans = append(spans, b.Spans...)
		events = append(events, b.Events...)
		usage += len(b.Usage)
	}
	return
}

type rig struct {
	recorder *tracing.Recorder
	ingestor *tracing.Ingestor
	receiver *otlp.Receiver
	sink     *memorySink
	attempt  *tracing.Attempt
	agent    *tracing.Span
}

func newRig(t *testing.T, cfg tracing.Config, gate chan struct{}) *rig {
	t.Helper()
	sink := &memorySink{gate: gate}
	cfg.FlushInterval = time.Millisecond
	recorder, err := tracing.New(sink, cfg)
	if err != nil {
		t.Fatal(err)
	}
	ingestor, err := tracing.NewIngestor(recorder)
	if err != nil {
		t.Fatal(err)
	}
	receiver, err := otlp.Start(otlp.SinkFor(ingestor))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = receiver.Close(ctx)
		ingestor.Close()
		_ = recorder.Close(ctx)
	})
	attemptInfo := tracing.AttemptInfo{
		ProjectUID:   "p",
		IssueUID:     "i",
		ExecutionUID: "e",
		Attempt:      1,
		Name:         "Run",
	}
	attempt := recorder.Begin(attemptInfo)
	agentSpan := attempt.Start(attempt.Root(), "AGENT", "agent", observability.SourceAeRuntime, "agent", nil)
	return &rig{recorder, ingestor, receiver, sink, attempt, agentSpan}
}

func (r *rig) ids() (trace, span []byte) {
	parts := strings.Split(r.attempt.Traceparent(r.agent), "-")
	trace, _ = hex.DecodeString(parts[1])
	span, _ = hex.DecodeString(parts[2])
	return
}

func (r *rig) post(t *testing.T, path string, message proto.Message, token string) *http.Response {
	t.Helper()
	body, err := proto.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	return r.raw(t, path, body, token)
}

func (r *rig) raw(t *testing.T, path string, body []byte, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, r.receiver.Endpoint()+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/x-protobuf")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func str(k, v string) *common.KeyValue {
	return &common.KeyValue{
		Key:   k,
		Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: v}},
	}
}

func num(k string, v int64) *common.KeyValue {
	return &common.KeyValue{Key: k, Value: &common.AnyValue{Value: &common.AnyValue_IntValue{IntValue: v}}}
}

func logRequest(trace, span []byte, at time.Time, attrs ...*common.KeyValue) *logs.ExportLogsServiceRequest {
	return &logs.ExportLogsServiceRequest{
		ResourceLogs: []*logsdata.ResourceLogs{{
			ScopeLogs: []*logsdata.ScopeLogs{{
				LogRecords: []*logsdata.LogRecord{{TraceId: trace, SpanId: span, TimeUnixNano: uint64(at.UnixNano()), Attributes: attrs}},
			}},
		}},
	}
}

func TestProviderLogsCorrelateToTheTurnSpanWithoutTouchingTheUsageLedger(t *testing.T) {
	r := newRig(t, tracing.Config{}, nil)
	trace, span := r.ids()
	at := time.Now().UTC()
	req := logRequest(trace, span, at, str("event.name", "api_request"), str("model", "m1"), str("request_id", "req-1"),
		num("input_tokens", 12), num("output_tokens", 5), num("cache_read_tokens", 3), str("prompt", "SECRET PROMPT"))
	for range 2 { // a sender retry of the same export
		if resp := r.post(t, "/v1/logs", req, r.receiver.Token()); resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
	}
	if err := r.recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	_, events, usage := r.sink.all()
	var got *observability.Event
	for i := range events {
		if events[i].Name == "api_request" {
			if got != nil {
				t.Fatal("a retried export must be stored once")
			}
			got = &events[i]
		}
	}
	if got == nil || got.Source != observability.SourceNativeHarness || got.SpanUID != r.agent.UID() {
		t.Fatalf("event must attach to the AGENT span as provider evidence: %+v", got)
	}
	want := map[string]string{"model": "m1", "request_id": "req-1", "input_tokens": "12", "output_tokens": "5",
		"cache_read_tokens": "3", "evidence": "provider_telemetry", "signal": "logs", "correlation": "span"}
	for k, v := range want {
		if got.Attributes[k] != v {
			t.Fatalf("attribute %s = %q, want %q (%v)", k, got.Attributes[k], v, got.Attributes)
		}
	}
	if _, leaked := got.Attributes["prompt"]; leaked || usage != 0 {
		t.Fatalf("prompts must never be copied and provider events must not feed the usage ledger: %v usage=%d", got.Attributes, usage)
	}
	if s := r.ingestor.Stats(); s.Records != 1 || s.Duplicates != 1 || s.Admitted != 2 {
		t.Fatalf("stats: %+v", s)
	}
}

func TestProviderSpansBecomeChildrenAndUnknownTracesAreNeverInvented(t *testing.T) {
	r := newRig(t, tracing.Config{}, nil)
	trace, span := r.ids()
	start := time.Now().UTC().Add(-time.Second)
	good := &tracedata.Span{
		TraceId:           trace,
		SpanId:            []byte{1, 1, 1, 1, 1, 1, 1, 1},
		ParentSpanId:      span,
		Name:              "llm request",
		StartTimeUnixNano: uint64(start.UnixNano()),
		EndTimeUnixNano:   uint64(start.Add(400 * time.Millisecond).UnixNano()),
		Status:            &tracedata.Status{Code: tracedata.Status_STATUS_CODE_ERROR},
	}
	orphanParent := &tracedata.Span{
		TraceId:           trace,
		SpanId:            []byte{2, 2, 2, 2, 2, 2, 2, 2},
		ParentSpanId:      []byte{9, 9, 9, 9, 9, 9, 9, 9},
		Name:              "tool",
		StartTimeUnixNano: uint64(start.UnixNano()),
	}
	unknown := &tracedata.Span{
		TraceId:           bytes.Repeat([]byte{7}, 16),
		SpanId:            []byte{3, 3, 3, 3, 3, 3, 3, 3},
		Name:              "stranger",
		StartTimeUnixNano: uint64(start.UnixNano()),
	}
	secret := &tracedata.Span{
		TraceId:           trace,
		SpanId:            []byte{4, 4, 4, 4, 4, 4, 4, 4},
		Name:              "run sk-ant-abc123",
		StartTimeUnixNano: uint64(start.UnixNano()),
	}
	req := &traces.ExportTraceServiceRequest{
		ResourceSpans: []*tracedata.ResourceSpans{{
			ScopeSpans: []*tracedata.ScopeSpans{{
				Spans: []*tracedata.Span{good, orphanParent, unknown, secret},
			}},
		}},
	}
	if resp := r.post(t, "/v1/traces", req, r.receiver.Token()); resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if err := r.recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	spans, _, _ := r.sink.all()
	byName := map[string]observability.Span{}
	for _, s := range spans {
		byName[s.Name] = s
	}
	if llm := byName["llm_request"]; llm.ParentUID != r.agent.UID() || llm.Kind != "PROVIDER" || llm.Source != observability.SourceNativeHarness || llm.Attributes["correlation"] != "span" {
		t.Fatalf("provider span must be a child of the turn span: %+v", llm)
	}
	if tool := byName["tool"]; tool.ParentUID != r.attempt.Root().UID() || tool.Attributes["correlation"] != "trace" {
		t.Fatalf("an unknown parent attaches to the root and says so: %+v", tool)
	}
	if _, ok := byName["stranger"]; ok || r.ingestor.Stats().Uncorrelated != 1 {
		t.Fatalf("a trace this process never issued must not be stored: %+v", r.ingestor.Stats())
	}
	for _, s := range spans {
		if strings.Contains(s.Name, "sk-ant") {
			t.Fatalf("secret-shaped provider name must not be stored: %q", s.Name)
		}
	}
	var failed bool
	r.sink.mu.Lock()
	for _, b := range r.sink.batches {
		for _, o := range b.SpanOutcomes {
			if o.Status == observability.SpanStatusFailed && o.DurationMS != nil && *o.DurationMS == 400 {
				failed = true
			}
		}
	}
	r.sink.mu.Unlock()
	if !failed {
		t.Fatal("provider status and duration must be preserved")
	}
}

func TestMetricsAreCountedNotStoredBecauseTheyCarryNoTrace(t *testing.T) {
	r := newRig(t, tracing.Config{}, nil)
	point := &metricsdata.NumberDataPoint{}
	req := &metrics.ExportMetricsServiceRequest{
		ResourceMetrics: []*metricsdata.ResourceMetrics{{
			ScopeMetrics: []*metricsdata.ScopeMetrics{{
				Metrics: []*metricsdata.Metric{{
					Name: "tokens",
					Data: &metricsdata.Metric_Sum{
						Sum: &metricsdata.Sum{DataPoints: []*metricsdata.NumberDataPoint{point, point}},
					},
				}},
			}},
		}},
	}
	if resp := r.post(t, "/v1/metrics", req, r.receiver.Token()); resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	before, _, _ := r.sink.all()
	if err := r.recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	after, _, usage := r.sink.all()
	if s := r.ingestor.Stats(); s.MetricPoints != 2 || s.Records != 0 || usage != 0 || len(after) < len(before) {
		t.Fatalf("metrics must be counted only: %+v", s)
	}
}

func TestReceiverRejectsUnauthenticatedMalformedAndOversizedRequests(t *testing.T) {
	r := newRig(t, tracing.Config{}, nil)
	if resp := r.raw(t, "/v1/logs", nil, "wrong"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("auth: %d", resp.StatusCode)
	}
	if resp := r.raw(t, "/v1/logs", []byte{0xff, 0xff}, r.receiver.Token()); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed: %d", resp.StatusCode)
	}
	if resp := r.raw(t, "/v1/logs", bytes.Repeat([]byte{0}, 2<<20+1), r.receiver.Token()); resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize: %d", resp.StatusCode)
	}
	if s := r.receiver.Stats(); s.Unauthorized != 1 || s.Malformed != 1 || s.TooLarge != 1 {
		t.Fatalf("receiver counters: %+v", s)
	}
	if s := r.ingestor.Stats(); s.Admitted != 0 || s.Records != 0 {
		t.Fatalf("a refused request must reach nothing: %+v", s)
	}
}

func TestBackpressureAsksForRetryAndTheRetryStoresEachRecordOnce(t *testing.T) {
	gate := make(chan struct{})
	r := newRig(t, tracing.Config{QueueSize: 3, Retries: -1}, gate)
	trace, span := r.ids()
	base := time.Now().UTC()
	var records []*logsdata.LogRecord
	for i := range 20 {
		records = append(records, &logsdata.LogRecord{
			TraceId:      trace,
			SpanId:       span,
			TimeUnixNano: uint64(base.Add(time.Duration(i) * time.Millisecond).UnixNano()),
			Attributes:   []*common.KeyValue{str("event.name", "api_request"), str("request_id", "req-"+string(rune('a'+i)))},
		})
	}
	req := &logs.ExportLogsServiceRequest{
		ResourceLogs: []*logsdata.ResourceLogs{{ScopeLogs: []*logsdata.ScopeLogs{{LogRecords: records}}}},
	}
	resp := r.post(t, "/v1/logs", req, r.receiver.Token())
	if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("a full queue must ask the sender to retry: %d", resp.StatusCode)
	}
	close(gate)
	if err := r.recorder.Flush(t.Context()); err == nil {
		t.Log("flush reported the dropped fragments as expected only when loss occurred")
	}
	for range 5 { // the sender keeps retrying until accepted
		if resp = r.post(t, "/v1/logs", req, r.receiver.Token()); resp.StatusCode == http.StatusOK {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("retry never admitted: %d", resp.StatusCode)
	}
	if err := r.recorder.Flush(t.Context()); err != nil && !strings.Contains(err.Error(), "dropped") {
		t.Fatal(err)
	}
	_, events, _ := r.sink.all()
	seen := map[string]int{}
	for _, e := range events {
		if e.Name == "api_request" {
			seen[e.Attributes["request_id"]]++
		}
	}
	if len(seen) != 20 {
		t.Fatalf("every record must be stored after retries: %d of 20", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("record %s stored %d times", id, n)
		}
	}
}

func TestIngestionStopsAfterShutdown(t *testing.T) {
	r := newRig(t, tracing.Config{}, nil)
	r.ingestor.Close()
	trace, span := r.ids()
	resp := r.post(t, "/v1/logs", logRequest(trace, span, time.Now(), str("event.name", "late")), r.receiver.Token())
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("a closed ingestor must refuse work: %d", resp.StatusCode)
	}
	if s := r.ingestor.Stats(); s.Rejected != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestProviderLogsWithoutTraceContextCorrelateThroughTheBoundSession(t *testing.T) {
	r := newRig(t, tracing.Config{}, nil)
	r.attempt.BindSession(r.agent, "sess-1")
	at := time.Now().UTC()
	// The provider names only its session: no trace ID, no span ID.
	bound := logRequest(nil, nil, at, str("event.name", "api_request"), str("session.id", "sess-1"), str("request_id", "req-9"), num("input_tokens", 7))
	stranger := logRequest(nil, nil, at.Add(time.Second), str("event.name", "api_request"), str("session.id", "someone-else"))
	hostile := logRequest(nil, nil, at.Add(2*time.Second), str("event.name", "api_request"), str("session.id", "sess-1 \n injected"))
	unknownTrace := logRequest(make([]byte, 16), nil, at.Add(3*time.Second), str("event.name", "api_request"), str("session.id", "sess-1"))
	unknownTrace.ResourceLogs[0].ScopeLogs[0].LogRecords[0].TraceId[0] = 1
	for _, req := range []*logs.ExportLogsServiceRequest{bound, bound, stranger, hostile, unknownTrace} { // bound is a sender retry
		if resp := r.post(t, "/v1/logs", req, r.receiver.Token()); resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
	}
	if err := r.recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	_, events, usage := r.sink.all()
	var got []observability.Event
	for _, e := range events {
		if e.Name == "api_request" {
			got = append(got, e)
		}
	}
	if len(got) != 1 {
		t.Fatalf("only the bound session may be stored, once: %d events", len(got))
	}
	if got[0].SpanUID != r.agent.UID() || got[0].Attributes["correlation"] != "session" || got[0].Attributes["request_id"] != "req-9" {
		t.Fatalf("event must attach to the bound turn span and say how: %+v", got[0])
	}
	if _, leaked := got[0].Attributes["session.id"]; leaked || usage != 0 {
		t.Fatalf("the session id is a lookup key, not stored evidence, and the usage ledger stays untouched: %v usage=%d", got[0].Attributes, usage)
	}
	if s := r.ingestor.Stats(); s.Records != 1 || s.Duplicates != 1 || s.Uncorrelated != 3 {
		t.Fatalf("stats: %+v", s)
	}
}

func TestTraceContextOutranksAmbiguousResumedSession(t *testing.T) {
	r := newRig(t, tracing.Config{}, nil)
	other := r.attempt.Start(r.attempt.Root(), "AGENT", "agent two", observability.SourceAeRuntime, "agent-two", nil)
	r.attempt.BindSession(r.agent, "sess-2")
	r.attempt.BindSession(other, "sess-2") // the session was resumed by a later turn
	trace, span := r.ids()
	at := time.Now().UTC()
	// Same session, but this record carries a real trace context: it wins.
	withTrace := logRequest(trace, span, at, str("event.name", "with_trace"), str("session.id", "sess-2"))
	// The resource, not the record, names the session.
	viaResource := &logs.ExportLogsServiceRequest{
		ResourceLogs: []*logsdata.ResourceLogs{{
			Resource: &resourcev1.Resource{Attributes: []*common.KeyValue{str("session.id", "sess-2")}},
			ScopeLogs: []*logsdata.ScopeLogs{{
				LogRecords: []*logsdata.LogRecord{{
					TimeUnixNano: uint64(at.Add(time.Second).UnixNano()),
					Attributes:   []*common.KeyValue{str("event.name", "via_resource")},
				}},
			}},
		}},
	}
	for _, req := range []*logs.ExportLogsServiceRequest{withTrace, viaResource} {
		if resp := r.post(t, "/v1/logs", req, r.receiver.Token()); resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
	}
	if err := r.recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	_, events, _ := r.sink.all()
	byName := map[string]observability.Event{}
	for _, e := range events {
		byName[e.Name] = e
	}
	if e := byName["with_trace"]; e.SpanUID != r.agent.UID() || e.Attributes["correlation"] != "span" {
		t.Fatalf("a trace context must win over the session: %+v", e)
	}
	if _, ok := byName["via_resource"]; ok {
		t.Fatal("session-only telemetry after resume must remain unresolved")
	}
	if stats := r.ingestor.Stats(); stats.Uncorrelated != 1 {
		t.Fatalf("ambiguous session must be counted as uncorrelated: %+v", stats)
	}
}
