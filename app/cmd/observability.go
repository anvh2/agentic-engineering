package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"sync"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/handler/otlp"
	tracerapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/tracer/api"
	"github.com/go-logr/logr"

	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
)

const (
	pipelineActive      = "ACTIVE"
	pipelineDegraded    = "DEGRADED"
	pipelineUnavailable = "UNAVAILABLE"
)

type observabilityRuntime struct {
	database io.Closer
	store    *duckdb.Store
	recorder *tracing.Recorder
	ingestor *tracing.Ingestor
	receiver *otlp.Receiver

	mu          sync.Mutex
	unavailable string
	degraded    map[string]bool
}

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
	rt.database, rt.store, rt.recorder = database, store, recorder
	if ingestor, ingestErr := tracing.NewIngestor(recorder); ingestErr != nil {
		rt.degrade("otlp_ingestor_unavailable")
	} else if receiver, receiverErr := otlp.Start(otlp.SinkFor(ingestor)); receiverErr != nil {
		rt.degrade("otlp_receiver_unavailable")
	} else {
		rt.ingestor, rt.receiver = ingestor, receiver
	}
	return rt, nil
}

func (r *observabilityRuntime) tracer() *tracing.Recorder {
	if r == nil {
		return nil
	}
	return r.recorder
}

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

func (r *observabilityRuntime) telemetryDegraded(kind agent.Kind, reason string) {
	if r != nil {
		r.degrade(fmt.Sprintf("%s_%s", kind, reason))
	}
}

func (r *observabilityRuntime) targets() execruntime.TelemetryTargets {
	if r == nil || r.receiver == nil {
		return execruntime.TelemetryTargets{}
	}
	return execruntime.TelemetryTargets{
		Claude: &agent.ClaudeTelemetry{Endpoint: r.receiver.Endpoint(), Token: r.receiver.Token()},
	}
}

func (r *observabilityRuntime) health(traceUID string) (tracerapi.Persistence, bool) {
	if r == nil || r.recorder == nil {
		return tracerapi.Persistence{}, false
	}
	h, known := r.recorder.Health(traceUID)
	return tracerapi.Persistence{
		Dropped:   h.Dropped,
		Failed:    h.Failed,
		Abandoned: h.Abandoned,
		Pending:   h.Pending,
	}, known
}

func (r *observabilityRuntime) pipeline() tracerapi.Observability {
	if r == nil {
		return tracerapi.Observability{
			State:     pipelineUnavailable,
			Reasons:   []string{"observability_not_started"},
			Providers: map[string]string{},
		}
	}
	r.mu.Lock()
	reasons := make([]string, 0, len(r.degraded)+2)
	for reason := range r.degraded {
		reasons = append(reasons, reason)
	}
	unavailable := r.unavailable
	r.mu.Unlock()
	out := tracerapi.Observability{
		Providers: map[string]string{"CLAUDE": "NOT_CONFIGURED", "CODEX": "NOT_CONFIGURED"},
	}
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
	if r.database != nil {
		if errors.Is(recorderErr, tracing.ErrWriterRunning) {
			errs = append(errs, errors.New("observability store left open: telemetry writer still running"))
		} else {
			errs = append(errs, r.database.Close())
		}
	}
	return errors.Join(errs...)
}
