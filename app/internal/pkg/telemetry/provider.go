// Package telemetry owns the application-local OpenTelemetry SDK.
package telemetry

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

type Config struct {
	Exporter     sdktrace.SpanExporter
	BatchOptions []sdktrace.BatchSpanProcessorOption
}

type Provider struct {
	sdk        *sdktrace.TracerProvider
	propagator propagation.TextMapPropagator
}

// New owns the exporter when supplied. No global SDK or environment settings
// are changed. Until an exporter is configured, spans are not recorded.
func New(cfg Config) *Provider {
	options := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(resource.NewSchemaless(
			attribute.String("service.name", "agentic-engineering"),
		)),
		sdktrace.WithSampler(sdktrace.NeverSample()),
	}
	if cfg.Exporter != nil {
		options = append(options,
			sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.AlwaysSample())),
			sdktrace.WithBatcher(cfg.Exporter, cfg.BatchOptions...),
		)
	}
	return &Provider{
		sdk:        sdktrace.NewTracerProvider(options...),
		propagator: propagation.TraceContext{},
	}
}

func (p *Provider) Tracer(scope string) trace.Tracer {
	return p.sdk.Tracer(scope)
}

func (p *Provider) Propagator() propagation.TextMapPropagator {
	return p.propagator
}

func (p *Provider) ForceFlush(ctx context.Context) error {
	if p == nil {
		return errors.New("telemetry provider unavailable")
	}
	return p.sdk.ForceFlush(ctx)
}

func (p *Provider) Shutdown(ctx context.Context) error {
	if p == nil {
		return nil
	}
	return p.sdk.Shutdown(ctx)
}
