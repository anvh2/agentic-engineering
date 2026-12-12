package tracing

import (
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	logsv1 "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	metricsv1 "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	tracev1 "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	otlpmetrics "go.opentelemetry.io/proto/otlp/metrics/v1"
	otlptrace "go.opentelemetry.io/proto/otlp/trace/v1"
)

// ErrBackpressure tells the sender to retry: the recorder queue is full, so
// nothing from this request beyond what already persisted was admitted.
var ErrBackpressure = errors.New("telemetry queue full")

// ErrIngestClosed reports that the ingestor no longer accepts payloads.
var ErrIngestClosed = errors.New("telemetry ingestion closed")

// Per-request bounds. A payload can be 2 MiB; what it may add to the trace is
// bounded separately so one export cannot flood a trace.
const (
	maxSpansPerRequest = 512
	maxLogsPerRequest  = 512
)

// IngestStats are process-lifetime counters for provider telemetry.
type IngestStats struct {
	Admitted     uint64 // requests fully handled
	Rejected     uint64 // requests refused for backpressure or shutdown
	Records      uint64 // spans and events stored as new evidence
	Duplicates   uint64 // records already stored (sender retry or replay)
	Uncorrelated uint64 // records naming no known trace, never attached to one
	Malformed    uint64 // records unusable as evidence (for example no timestamp)
	Truncated    uint64 // records beyond the per-request bound
	MetricPoints uint64 // metric points received; they carry no trace, so none are stored
}

// Ingestor turns provider OTLP into trace evidence through the one recorder
// pipeline. It is synchronous and bounded: normalization is CPU only, and
// persistence is the recorder's non-blocking queue, so admission never does
// database I/O and never retains the raw payload.
//
// Provider telemetry is stored as spans and events marked NATIVE_HARNESS with
// the evidence "provider_telemetry". Token figures it carries stay event
// attributes: the usage ledger is fed only by the native stream, so one
// provider request seen through both paths is never counted twice.
type Ingestor struct {
	rec    *Recorder
	closed atomic.Bool

	admitted, rejected, records, duplicates, uncorrelated, malformed, truncated, points atomic.Uint64
}

func NewIngestor(rec *Recorder) (*Ingestor, error) {
	if rec == nil {
		return nil, errors.New("recorder is required")
	}
	return &Ingestor{rec: rec}, nil
}

// Close stops admission. Payloads already handed to the recorder are drained by it.
func (i *Ingestor) Close() { i.closed.Store(true) }

func (i *Ingestor) Stats() IngestStats {
	return IngestStats{
		Admitted:     i.admitted.Load(),
		Rejected:     i.rejected.Load(),
		Records:      i.records.Load(),
		Duplicates:   i.duplicates.Load(),
		Uncorrelated: i.uncorrelated.Load(),
		Malformed:    i.malformed.Load(),
		Truncated:    i.truncated.Load(),
		MetricPoints: i.points.Load(),
	}
}

type outcome int

const (
	stored outcome = iota
	duplicate
	refused
)

func (i *Ingestor) tally(o outcome, backpressure *bool) {
	switch o {
	case stored:
		i.records.Add(1)
	case duplicate:
		i.duplicates.Add(1)
	case refused:
		*backpressure = true
	}
}

func (i *Ingestor) finish(backpressure bool) error {
	if backpressure {
		i.rejected.Add(1)
		return ErrBackpressure
	}
	i.admitted.Add(1)
	return nil
}

func (i *Ingestor) IngestTraces(req *tracev1.ExportTraceServiceRequest) error {
	if i.closed.Load() {
		i.rejected.Add(1)
		return ErrIngestClosed
	}
	var backpressure bool
	seen := 0
	for _, resource := range req.GetResourceSpans() {
		for _, scope := range resource.GetScopeSpans() {
			for _, span := range scope.GetSpans() {
				if seen++; seen > maxSpansPerRequest {
					i.truncated.Add(1)
					continue
				}
				a, bound := i.resolve(traceHex(span.GetTraceId()), resource.GetResource().GetAttributes(), span.GetAttributes())
				if a == nil {
					i.uncorrelated.Add(1)
					continue
				}
				start := nanos(span.GetStartTimeUnixNano())
				if start.IsZero() {
					i.malformed.Add(1)
					continue
				}
				parent, how := a.correlateOr(hex.EncodeToString(span.GetParentSpanId()), bound)
				attrs := evidenceAttributes(span.GetAttributes(), "traces", how)
				status := observability.SpanStatusSucceeded
				if span.GetStatus().GetCode() == otlptrace.Status_STATUS_CODE_ERROR {
					status = observability.SpanStatusFailed
				}
				i.tally(a.importSpan(parent, hex.EncodeToString(span.GetSpanId()), safeName(span.GetName(), "provider.span"),
					start, nanos(span.GetEndTimeUnixNano()), status, attrs), &backpressure)
			}
		}
	}
	return i.finish(backpressure)
}

func (i *Ingestor) IngestLogs(req *logsv1.ExportLogsServiceRequest) error {
	if i.closed.Load() {
		i.rejected.Add(1)
		return ErrIngestClosed
	}
	var backpressure bool
	seen := 0
	for _, resource := range req.GetResourceLogs() {
		for _, scope := range resource.GetScopeLogs() {
			for _, record := range scope.GetLogRecords() {
				if seen++; seen > maxLogsPerRequest {
					i.truncated.Add(1)
					continue
				}
				a, bound := i.resolve(traceHex(record.GetTraceId()), resource.GetResource().GetAttributes(), record.GetAttributes())
				if a == nil {
					i.uncorrelated.Add(1)
					continue
				}
				at := nanos(record.GetTimeUnixNano())
				if at.IsZero() {
					at = nanos(record.GetObservedTimeUnixNano())
				}
				if at.IsZero() {
					i.malformed.Add(1)
					continue
				}
				spanID := hex.EncodeToString(record.GetSpanId())
				parent, how := a.correlateOr(spanID, bound)
				attrs := evidenceAttributes(record.GetAttributes(), "logs", how)
				name := safeName(logName(record), "provider.log")
				i.tally(a.importEvent(parent, name, spanID, at, attrs), &backpressure)
			}
		}
	}
	return i.finish(backpressure)
}

// IngestMetrics counts what arrived. Metric points carry no trace context, so
// attaching them to an attempt would be a guess; they are not stored.
func (i *Ingestor) IngestMetrics(req *metricsv1.ExportMetricsServiceRequest) error {
	if i.closed.Load() {
		i.rejected.Add(1)
		return ErrIngestClosed
	}
	var n uint64
	for _, resource := range req.GetResourceMetrics() {
		for _, scope := range resource.GetScopeMetrics() {
			for _, metric := range scope.GetMetrics() {
				n += metricPoints(metric)
			}
		}
	}
	i.points.Add(n)
	return i.finish(false)
}

func metricPoints(m *otlpmetrics.Metric) uint64 {
	switch data := m.GetData().(type) {
	case *otlpmetrics.Metric_Gauge:
		return uint64(len(data.Gauge.GetDataPoints()))
	case *otlpmetrics.Metric_Sum:
		return uint64(len(data.Sum.GetDataPoints()))
	case *otlpmetrics.Metric_Histogram:
		return uint64(len(data.Histogram.GetDataPoints()))
	case *otlpmetrics.Metric_ExponentialHistogram:
		return uint64(len(data.ExponentialHistogram.GetDataPoints()))
	case *otlpmetrics.Metric_Summary:
		return uint64(len(data.Summary.GetDataPoints()))
	}
	return 0
}

// sessionKeys are the attributes a provider uses to name its own session.
var sessionKeys = []string{"session.id", "conversation.id"}

// resolve finds the attempt a record belongs to. A W3C trace ID is exact
// evidence; an unknown ID must not be overridden by a session hint. Session
// fallback is allowed only when the record carries no trace ID and the session
// identifies one turn unambiguously.
func (i *Ingestor) resolve(traceID string, resource, record []*commonv1.KeyValue) (*Attempt, *Span) {
	if traceID != "" {
		return i.rec.attemptFor(traceID), nil
	}
	for _, attrs := range [][]*commonv1.KeyValue{record, resource} {
		for _, key := range sessionKeys {
			for _, kv := range attrs {
				if kv.GetKey() != key {
					continue
				}
				id := kv.GetValue().GetStringValue()
				if id == "" || len(id) > 128 || !identifier(id) {
					continue
				}
				if b, ok := i.rec.sessionFor(id); ok {
					return b.attempt, b.span
				}
			}
		}
	}
	return nil, nil
}

// correlateOr is correlate with a session-bound fallback: a span ID this
// attempt handed out still wins, then the bound turn, then the trace root.
func (a *Attempt) correlateOr(spanID string, bound *Span) (*Span, string) {
	if parent, how := a.correlate(spanID); how == "span" {
		return parent, how
	}
	if bound != nil {
		return bound, "session"
	}
	return a.root, "trace"
}

// correlate resolves a parent span ID to a span this attempt handed out. An
// unknown or absent parent attaches to the root and says so.
func (a *Attempt) correlate(spanID string) (*Span, string) {
	a.mu.Lock()
	span := a.parents[spanID]
	a.mu.Unlock()
	if span != nil {
		return span, "span"
	}
	return a.root, "trace"
}

// importSpan stores one provider span under parent. A record is marked sent
// only once the recorder accepted it, so a retried request after backpressure
// stores what is missing and nothing twice.
func (a *Attempt) importSpan(parent *Span, spanID, name string, start, end time.Time, status observability.SpanStatus, attrs map[string]string) outcome {
	spanUID := uid("span", a.trace.UID, "otlp", spanID)
	if !a.markNew(spanUID) {
		return duplicate
	}
	batch := observability.Batch{
		Trace: a.trace,
		Spans: []observability.Span{{
			UID:        spanUID,
			ParentUID:  parent.uid,
			Name:       name,
			Kind:       "PROVIDER",
			Status:     observability.SpanStatusRunning,
			Source:     observability.SourceNativeHarness,
			StartedAt:  start,
			Attributes: attrs,
		}},
	}
	if !end.IsZero() {
		if end.Before(start) {
			end = start
		}
		ms := end.Sub(start).Milliseconds()
		batch.SpanOutcomes = []observability.SpanOutcome{{
			UID:        uid("outcome", spanUID),
			SpanUID:    spanUID,
			Status:     status,
			EndedAt:    end,
			DurationMS: &ms,
		}}
	}
	if !a.recorder.Submit(batch) {
		a.unmark(spanUID)
		return refused
	}
	return stored
}

func (a *Attempt) importEvent(parent *Span, name, spanID string, at time.Time, attrs map[string]string) outcome {
	eventUID := uid("event", a.trace.UID, "otlp", spanID, name, strconv.FormatInt(at.UnixNano(), 10), attrs["request_id"])
	if !a.markNew(eventUID) {
		return duplicate
	}
	batch := observability.Batch{
		Trace: a.trace,
		Events: []observability.Event{{
			UID:        eventUID,
			SpanUID:    parent.uid,
			Name:       name,
			OccurredAt: at,
			Source:     observability.SourceNativeHarness,
			Attributes: attrs,
		}},
	}
	if !a.recorder.Submit(batch) {
		a.unmark(eventUID)
		return refused
	}
	return stored
}

func (a *Attempt) markNew(uid string) bool { return a.once(uid) }

func (a *Attempt) unmark(uid string) {
	a.mu.Lock()
	delete(a.sent, uid)
	a.mu.Unlock()
}

func traceHex(id []byte) string {
	if len(id) != 16 {
		return ""
	}
	return hex.EncodeToString(id)
}

// nanos converts OTLP time. Zero means the sender gave none; it is never invented.
func nanos(n uint64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, int64(n)).UTC().Truncate(time.Microsecond)
}

// evidenceAttributes keeps only identifier-valued, allowlisted facts. Prompts,
// tool output and arbitrary provider attributes are never copied. The key
// aliases follow public GenAI conventions and are not verified against a
// native run.
func evidenceAttributes(in []*commonv1.KeyValue, signal, correlation string) map[string]string {
	out := map[string]string{"evidence": "provider_telemetry", "signal": signal, "correlation": correlation}
	byKey := make(map[string]*commonv1.AnyValue, len(in))
	for _, kv := range in {
		if _, dup := byKey[kv.GetKey()]; !dup {
			byKey[kv.GetKey()] = kv.GetValue()
		}
	}
	// Fixed field and alias order keeps the result independent of sender order.
	for _, field := range attributeFields {
		for _, alias := range attributeAliases[field] {
			value, present := byKey[alias]
			if !present {
				continue
			}
			if text, ok := attributeValue(value, numericFields[field]); ok {
				out[field] = text
				break
			}
		}
	}
	return out
}

var attributeFields = []string{"model", "request_id", "input_tokens", "output_tokens", "cache_read_tokens", "cache_creation_tokens", "reasoning_tokens"}

var attributeAliases = map[string][]string{
	"model":                 {"model", "gen_ai.request.model", "gen_ai.response.model"},
	"request_id":            {"request_id", "gen_ai.response.id", "request.id"},
	"input_tokens":          {"input_tokens", "gen_ai.usage.input_tokens", "input_token_count"},
	"output_tokens":         {"output_tokens", "gen_ai.usage.output_tokens", "output_token_count"},
	"cache_read_tokens":     {"cache_read_tokens", "cache_read_input_tokens", "cached_token_count"},
	"cache_creation_tokens": {"cache_creation_tokens", "cache_creation_input_tokens"},
	"reasoning_tokens":      {"reasoning_tokens", "reasoning_token_count"},
}

var numericFields = map[string]bool{
	"input_tokens": true, "output_tokens": true, "cache_read_tokens": true, "cache_creation_tokens": true, "reasoning_tokens": true,
}

// attributeValue returns an identifier-safe value. Counts must be
// non-negative integers; anything else is dropped rather than coerced.
func attributeValue(v *commonv1.AnyValue, numeric bool) (string, bool) {
	var text string
	switch x := v.GetValue().(type) {
	case *commonv1.AnyValue_IntValue:
		text = strconv.FormatInt(x.IntValue, 10)
	case *commonv1.AnyValue_StringValue:
		text = x.StringValue
	default:
		return "", false
	}
	if numeric {
		if n, err := strconv.ParseInt(text, 10, 64); err != nil || n < 0 {
			return "", false
		}
		return text, true
	}
	if text == "" || len(text) > 128 || !identifier(text) {
		return "", false
	}
	return text, true
}

func identifier(s string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:/-", r)) {
			return false
		}
	}
	return true
}

func logName(r interface {
	GetAttributes() []*commonv1.KeyValue
	GetBody() *commonv1.AnyValue
}) string {
	for _, kv := range r.GetAttributes() {
		if kv.GetKey() == "event.name" || kv.GetKey() == "name" {
			if s := kv.GetValue().GetStringValue(); s != "" {
				return s
			}
		}
	}
	return r.GetBody().GetStringValue()
}

// safeName makes a provider-chosen label storable: identifier characters
// only, bounded, and never carrying anything the store's secret screen refuses.
func safeName(name, fallback string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("._:/-", r):
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('_')
		}
		if b.Len() >= 80 {
			break
		}
	}
	out := b.String()
	lower := strings.ToLower(out)
	for _, marker := range []string{"sk-ant-", "ghp_", "github_pat_", "api_key", "password", "access_token"} {
		if strings.Contains(lower, marker) {
			return fallback
		}
	}
	if out == "" {
		return fallback
	}
	return out
}
