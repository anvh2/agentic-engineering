package observability

import "errors"

type TraceStatus string

const (
	TraceStatusRunning     TraceStatus = "RUNNING"
	TraceStatusSucceeded   TraceStatus = "SUCCEEDED"
	TraceStatusFailed      TraceStatus = "FAILED"
	TraceStatusStopped     TraceStatus = "STOPPED"
	TraceStatusInterrupted TraceStatus = "INTERRUPTED"
)

type SpanStatus string

const (
	SpanStatusRunning     SpanStatus = "RUNNING"
	SpanStatusSucceeded   SpanStatus = "SUCCEEDED"
	SpanStatusFailed      SpanStatus = "FAILED"
	SpanStatusStopped     SpanStatus = "STOPPED"
	SpanStatusUnavailable SpanStatus = "UNAVAILABLE"
)

type Source string

const (
	SourceAeRuntime     Source = "AE_RUNTIME"
	SourceNativeHarness Source = "NATIVE_HARNESS"
	SourceInferred      Source = "INFERRED"
)

type CostKind string

const (
	CostKindReported    CostKind = "REPORTED"
	CostKindEstimated   CostKind = "ESTIMATED"
	CostKindUnavailable CostKind = "UNAVAILABLE"
)

type ContextAction string

const (
	ContextActionAvailable ContextAction = "AVAILABLE"
	ContextActionSelected  ContextAction = "SELECTED"
	ContextActionInjected  ContextAction = "INJECTED"
	ContextActionReused    ContextAction = "REUSED"
	ContextActionRead      ContextAction = "READ"
	ContextActionSkipped   ContextAction = "SKIPPED"
	ContextActionRetrieved ContextAction = "RETRIEVED"
)

type CoverageStatus string

const (
	CoverageStatusComplete    CoverageStatus = "COMPLETE"
	CoverageStatusPartial     CoverageStatus = "PARTIAL"
	CoverageStatusUnavailable CoverageStatus = "UNAVAILABLE"
)

// ErrTraceNotFound reports that no telemetry was recorded for the attempt.
var ErrTraceNotFound = errors.New("execution trace not found")
