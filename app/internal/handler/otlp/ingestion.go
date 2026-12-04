package otlp

import (
	"context"
	"fmt"

	logs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	metrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	traces "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"
)

// Ingestion is the typed application service the receiver feeds. Each method
// must admit synchronously and return an error only when nothing further was
// admitted and the sender should retry.
type Ingestion interface {
	IngestTraces(*traces.ExportTraceServiceRequest) error
	IngestLogs(*logs.ExportLogsServiceRequest) error
	IngestMetrics(*metrics.ExportMetricsServiceRequest) error
}

// SinkFor adapts a typed Ingestion to the receiver's Sink.
func SinkFor(in Ingestion) Sink { return typedSink{in} }

type typedSink struct{ in Ingestion }

func (s typedSink) Admit(ctx context.Context, signal Signal, message proto.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	switch m := message.(type) {
	case *traces.ExportTraceServiceRequest:
		return s.in.IngestTraces(m)
	case *logs.ExportLogsServiceRequest:
		return s.in.IngestLogs(m)
	case *metrics.ExportMetricsServiceRequest:
		return s.in.IngestMetrics(m)
	}
	return fmt.Errorf("unsupported %s payload %T", signal, message)
}
