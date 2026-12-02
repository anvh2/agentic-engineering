package telemetry

import (
	"context"
	"time"
	"testing"

	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestProviderPropagationAndFlush(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	provider := New(Config{Exporter: exporter})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := provider.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	tracer := provider.Tracer("test")
	ctx, parent := tracer.Start(t.Context(), "parent")
	carrier := propagation.MapCarrier{}
	provider.Propagator().Inject(ctx, carrier)
	remote := provider.Propagator().Extract(t.Context(), carrier)
	_, child := tracer.Start(remote, "child")
	child.End()
	parent.End()
	if err := provider.ForceFlush(t.Context()); err != nil {
		t.Fatal(err)
	}
	spans := exporter.GetSpans()
	if len(spans) != 2 {
		t.Fatalf("expected two spans, got %d", len(spans))
	}
	if spans[0].Parent.SpanID() != spans[1].SpanContext.SpanID() ||
		spans[0].SpanContext.TraceID() != spans[1].SpanContext.TraceID() {
		t.Fatal("trace context not propagated")
	}
}

func TestProviderWithoutExporter(t *testing.T) {
	provider := New(Config{})
	_, span := provider.Tracer("test").Start(t.Context(), "disabled")
	if span.IsRecording() || !span.SpanContext().IsValid() {
		t.Error("expected non-recording span with valid context")
	}
	span.End()
	if err := provider.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
}
