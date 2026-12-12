package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"sync"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/handler/otlp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/telemetry"
	collaboration "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracer"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
)

// Pipeline states reported to the Tracer.
const (
	pipelineActive      = "ACTIVE"
	pipelineDegraded    = "DEGRADED"
	pipelineUnavailable = "UNAVAILABLE"
)

// observabilityRuntime owns the whole optional telemetry pipeline: the
// analytical store, the single recorder, the provider-telemetry ingestor and
// its authenticated loopback receiver. Every member may be absent. Absence is
// reported, never fatal: observability must not change business outcomes.
type observabilityRuntime struct {
	database io.Closer
	store    *duckdb.Store
	provider *telemetry.Provider
	recorder *tracing.Recorder
	ingestor *tracing.Ingestor
	receiver *otlp.Receiver

	mu          sync.Mutex
	unavailable string          // why there is no pipeline at all
	degraded    map[string]bool // stable reason identifiers, never error text
}

// startObservability always returns a runtime. When the store cannot start the
// runtime is a reporting shell: its error is returned alongside so the caller
// can log it, and the Tracer shows UNAVAILABLE.
func startObservability(ctx context.Context, dataDir string, log logr.Logger) (_ *observabilityRuntime, err error) {
	rt := &observabilityRuntime{degraded: map[string]bool{}}
	database, err := duckdb.Open(ctx, filepath.Join(dataDir, "observability.duckdb"))
	if err != nil {
		rt.unavailable = "store_unavailable"
		return rt, fmt.Errorf("open observability store: %w", err)
	}
	fail := func(reason string, cause error) (*observabilityRuntime, error) {
		rt.unavailable = reason
		return rt, errors.Join(cause, database.Close())
	}
	if err := duckdb.ApplyMigrations(ctx, database); err != nil {
		return fail("store_migration_failed", fmt.Errorf("migrate observability store: %w", err))
	}
	store, err := duckdb.New(database)
	if err != nil {
		return fail("store_unavailable", fmt.Errorf("initialize observability store: %w", err))
	}
	recorder, err := tracing.New(store, tracing.Config{Log: log.WithName("tracing")})
	if err != nil {
		return fail("recorder_unavailable", fmt.Errorf("start trace recorder: %w", err))
	}
	rt.database, rt.store, rt.recorder, rt.provider = database, store, recorder, telemetry.New(telemetry.Config{})
	// Provider telemetry is a further optional layer on top of execution
	// tracing: if it cannot start, executions are still traced.
	if ingestor, ingestErr := tracing.NewIngestor(recorder); ingestErr != nil {
		rt.degrade("otlp_ingestor_unavailable")
	} else if receiver, receiverErr := otlp.Start(otlp.SinkFor(ingestor)); receiverErr != nil {
		rt.degrade("otlp_receiver_unavailable")
	} else {
		rt.ingestor, rt.receiver = ingestor, receiver
	}
	return rt, nil
}

// tracer returns the execution trace recorder, or nil when observability is
// unavailable. Tracing is best effort and never gates an execution.
func (r *observabilityRuntime) tracer() *tracing.Recorder {
	if r == nil {
		return nil
	}
	return r.recorder
}

// reader returns the trace store or a true nil interface.
func (r *observabilityRuntime) reader() *duckdb.Store {
	if r == nil {
		return nil
	}
	return r.store
}

func (r *observabilityRuntime) degrade(reason string) {
	r.mu.Lock()
	r.degraded[reason] = true
	r.mu.Unlock()
}

// telemetryDegraded is the runner callback for a turn that ran without, or
// could not clean up, its optional telemetry.
func (r *observabilityRuntime) telemetryDegraded(kind agent.Kind, reason string) {
	if r != nil {
		r.degrade(fmt.Sprintf("%s_%s", kind, reason))
	}
}

// targets offers the receiver to Claude turns. Codex needs a private CODEX_HOME
// whose ownership and liveness only a native run can establish, so it is not
// offered: Codex turns run without provider telemetry and the pipeline says so.
func (r *observabilityRuntime) targets() collaboration.TelemetryTargets {
	if r == nil || r.receiver == nil {
		return collaboration.TelemetryTargets{}
	}
	return collaboration.TelemetryTargets{Claude: &agent.ClaudeTelemetry{Endpoint: r.receiver.Endpoint(), Token: r.receiver.Token()}}
}

func (r *observabilityRuntime) health(traceUID string) (tracer.Persistence, bool) {
	if r == nil || r.recorder == nil {
		return tracer.Persistence{}, false
	}
	h, known := r.recorder.Health(traceUID)
	return tracer.Persistence{Dropped: h.Dropped, Failed: h.Failed, Abandoned: h.Abandoned, Pending: h.Pending}, known
}

// pipeline describes the telemetry pipeline for the Tracer.
func (r *observabilityRuntime) pipeline() tracer.Observability {
	if r == nil {
		return tracer.Observability{State: pipelineUnavailable, Reasons: []string{"observability_not_started"}, Providers: map[string]string{}}
	}
	r.mu.Lock()
	reasons := make([]string, 0, len(r.degraded)+2)
	for reason := range r.degraded {
		reasons = append(reasons, reason)
	}
	unavailable := r.unavailable
	r.mu.Unlock()
	out := tracer.Observability{Providers: map[string]string{"CLAUDE": "NOT_CONFIGURED", "CODEX": "NOT_CONFIGURED"}}
	if unavailable != "" {
		out.State, out.Reasons = pipelineUnavailable, []string{unavailable}
		return out
	}
	if r.receiver != nil {
		out.Providers["CLAUDE"] = "ENABLED"
	}
	s := r.recorder.Stats()
	out.Persisted, out.Pending, out.Failed, out.Dropped, out.Abandoned = s.Persisted, s.Pending, s.Failed, s.Dropped, s.Abandoned
	if r.ingestor != nil {
		i := r.ingestor.Stats()
		out.Admitted, out.Rejected, out.Duplicates, out.Uncorrelated = i.Admitted, i.Rejected, i.Duplicates, i.Uncorrelated
	}
	if s.Failed+s.Dropped+s.Abandoned > 0 {
		reasons = append(reasons, "telemetry_fragments_lost")
	}
	sort.Strings(reasons)
	out.Reasons = reasons
	out.State = pipelineActive
	if len(reasons) > 0 {
		out.State = pipelineDegraded
	}
	return out
}

// close shuts the pipeline down from the producers inward: stop accepting
// provider telemetry, drain the recorder (cancelling its writer if the deadline
// expires), and close the store only once the writer has provably terminated.
// A writer that outlives its deadline keeps the store open: leaking it until
// process exit is safer than a write against a closed database.
func (r *observabilityRuntime) close(ctx context.Context) error {
	if r == nil {
		return nil
	}
	var errs []error
	if r.receiver != nil {
		errs = append(errs, r.receiver.Close(ctx))
	}
	if r.ingestor != nil {
		r.ingestor.Close()
	}
	var recorderErr error
	if r.recorder != nil {
		recorderErr = r.recorder.Close(ctx)
		errs = append(errs, recorderErr)
	}
	if r.provider != nil {
		errs = append(errs, r.provider.Shutdown(ctx))
	}
	if r.database != nil {
		if errors.Is(recorderErr, tracing.ErrWriterRunning) {
			errs = append(errs, errors.New("observability store left open: telemetry writer still running"))
		} else {
			errs = append(errs, r.database.Close())
		}
	}
	return errors.Join(errs...)
}
