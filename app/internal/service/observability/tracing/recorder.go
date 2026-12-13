// Package tracing records execution telemetry without ever blocking, or
// failing, the execution it observes. SQLite stays authoritative for lifecycle
// and budgets; this package feeds the analytical store only.
package tracing

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

// Sink persists one atomic batch. The DuckDB store implements it.
type Sink interface {
	Ingest(ctx context.Context, batch observability.Batch) error
}

// Config bounds the pipeline. Zero values select the defaults.
type Config struct {
	QueueSize     int           // submissions held before new ones are dropped
	BatchRows     int           // approximate rows merged into one transaction
	FlushInterval time.Duration // longest a submission waits for companions
	WriteTimeout  time.Duration // one persistence attempt
	Retries       int           // additional attempts per fragment after a failure
	RetryBackoff  time.Duration
	Log           logr.Logger // reports lost fragments; the zero value discards
}

func (c Config) withDefaults() Config {
	if c.QueueSize < 1 {
		c.QueueSize = 2048
	}
	if c.BatchRows < 1 {
		c.BatchRows = 512
	}
	if c.FlushInterval <= 0 {
		c.FlushInterval = 200 * time.Millisecond
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = 10 * time.Second
	}
	if c.Retries < 0 {
		c.Retries = 0
	} else if c.Retries == 0 {
		c.Retries = 2
	}
	if c.RetryBackoff <= 0 {
		c.RetryBackoff = 100 * time.Millisecond
	}
	return c
}

// Stats makes loss observable. The pipeline is bounded and best effort: when
// the queue is full or persistence keeps failing, telemetry is counted as
// dropped or failed, never retried without limit and never lossless.
type Stats struct {
	Submitted uint64 // accepted into the queue
	Persisted uint64 // fragments committed
	Dropped   uint64 // rejected: queue full or recorder closed
	Failed    uint64 // fragments abandoned after bounded retries
	Abandoned uint64 // accepted but never written because shutdown cancelled the writer
	Retried   uint64
	// ConflictingReplays counts provider records whose UID was already stored
	// with different content. Identical replays are deduplicated silently and
	// are not counted. A conflict is an anomaly, not proven redelivery: the
	// first stored row is kept, nothing is counted twice, the record is not
	// retried, and LastError names it.
	ConflictingReplays uint64
	Pending            uint64 // accepted and neither persisted, failed nor abandoned yet
	Queued             int
	LastError          string
}

// ErrIncomplete reports that telemetry was lost, not merely delayed. It is
// matched with errors.Is and carries the counts in an *IncompleteError.
var ErrIncomplete = errors.New("telemetry persistence incomplete")

// ErrWriterRunning reports that Close gave up waiting: the writer is still
// inside a sink call that ignored cancellation. The sink must stay open.
var ErrWriterRunning = errors.New("telemetry writer still running")

// IncompleteError says how much was lost in the window a Flush covered.
type IncompleteError struct{ Failed, Abandoned, Dropped uint64 }

func (e *IncompleteError) Error() string {
	return fmt.Sprintf("telemetry persistence incomplete: %d failed, %d abandoned, %d dropped", e.Failed, e.Abandoned, e.Dropped)
}

func (e *IncompleteError) Is(target error) bool { return target == ErrIncomplete }

// TraceHealth is what the recorder knows about one trace's persistence. It is
// process-local; losses are also written to the trace as a "telemetry.loss"
// event as soon as a later fragment of the trace persists.
type TraceHealth struct {
	Dropped, Failed, Abandoned uint64
	Pending                    uint64
}

// Complete reports whether nothing known about the trace was lost or is waiting.
func (h TraceHealth) Complete() bool {
	return h.Dropped == 0 && h.Failed == 0 && h.Abandoned == 0 && h.Pending == 0
}

// maxTrackedTraces bounds loss tracking. Past it a trace's health is unknown.
const maxTrackedTraces = 8192

// LossEventName is the event written to a trace once a loss can be persisted.
const LossEventName = "telemetry.loss"

type item struct {
	batch   observability.Batch
	barrier chan struct{}
}

// Recorder owns one writer goroutine and one bounded queue.
type Recorder struct {
	sink Sink
	cfg  Config

	mu     sync.RWMutex
	closed bool
	queue  chan item
	done   chan struct{}

	// runCtx bounds every persistence attempt and backoff. Close cancels it
	// when its own deadline expires, so the writer terminates instead of
	// writing after the owner closed the store.
	runCtx context.Context
	cancel context.CancelFunc

	submitted, persisted, dropped, failed, abandoned, retried, conflicting atomic.Uint64
	errMu                                                                  sync.Mutex
	lastError                                                              string

	flushMu  sync.Mutex
	reported lossCounters // loss already returned by a Flush

	attemptsMu sync.Mutex
	attempts   map[string]*Attempt // W3C trace ID -> attempt, bounded
	attemptLRU []string
	sessions   map[string]sessionBinding // native session ID -> turn span, bounded
	sessionLRU []string

	healthMu  sync.Mutex
	health    map[string]*traceLoss
	untracked bool // loss tracking overflowed: unknown traces are not "complete"
}

type traceLoss struct {
	dropped, failed, abandoned, pending uint64
	reported                            [3]uint64 // counts already written as a loss event
}

func New(sink Sink, cfg Config) (*Recorder, error) {
	if sink == nil {
		return nil, errors.New("telemetry sink is required")
	}
	cfg = cfg.withDefaults()
	runCtx, cancel := context.WithCancel(context.Background())
	r := &Recorder{
		sink:     sink,
		cfg:      cfg,
		queue:    make(chan item, cfg.QueueSize),
		done:     make(chan struct{}),
		runCtx:   runCtx,
		cancel:   cancel,
		health:   map[string]*traceLoss{},
		attempts: map[string]*Attempt{},
	}
	go r.run()
	return r, nil
}

// Submit never blocks. It reports false when the fragment was dropped.
func (r *Recorder) Submit(batch observability.Batch) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		r.dropped.Add(1)
		r.markLoss(batch.Trace.UID, lossDropped)
		return false
	}
	// Count before the send so the writer can never settle a fragment the
	// pending figure has not seen.
	r.markPending(batch.Trace.UID, 1)
	select {
	case r.queue <- item{batch: batch}:
		r.submitted.Add(1)
		return true
	default:
		r.markPending(batch.Trace.UID, -1)
		r.dropped.Add(1)
		r.markLoss(batch.Trace.UID, lossDropped)
		return false
	}
}

// Flush waits until every fragment submitted before it was settled. It returns
// nil only when no loss has occurred that an earlier Flush did not already
// report: a fragment that failed, was abandoned or was dropped yields an
// *IncompleteError once, so a nil result is evidence of persistence and not
// merely of a drained queue. Per-trace state stays available through Health.
func (r *Recorder) Flush(ctx context.Context) error {
	if r == nil {
		return nil
	}
	barrier := make(chan struct{})
	r.mu.RLock()
	if r.closed {
		r.mu.RUnlock()
		return r.reportLoss()
	}
	select {
	case r.queue <- item{barrier: barrier}:
		r.mu.RUnlock()
	case <-ctx.Done():
		r.mu.RUnlock()
		return ctx.Err()
	}
	select {
	case <-barrier:
		return r.reportLoss()
	case <-ctx.Done():
		return ctx.Err()
	}
}

type lossCounters struct{ failed, abandoned, dropped uint64 }

// reportLoss returns the loss no earlier Flush has reported, then marks it reported.
func (r *Recorder) reportLoss() error {
	r.flushMu.Lock()
	defer r.flushMu.Unlock()
	now := lossCounters{r.failed.Load(), r.abandoned.Load(), r.dropped.Load()}
	if now == r.reported {
		return nil
	}
	err := &IncompleteError{
		Failed:    now.failed - r.reported.failed,
		Abandoned: now.abandoned - r.reported.abandoned,
		Dropped:   now.dropped - r.reported.dropped,
	}
	r.reported = now
	return err
}

// Close stops accepting fragments, drains the queue and waits for the writer.
// When ctx expires first it cancels the writer, counts what it never wrote as
// abandoned and waits once more, bounded by writerGrace. The writer's contract:
// after Close returns nil it has terminated and will never touch the sink
// again. After ErrWriterRunning it may still be inside one sink call that
// ignored cancellation, so the caller must not close the store under it.
func (r *Recorder) Close(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	if !r.closed {
		r.closed = true
		close(r.queue)
	}
	r.mu.Unlock()
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
	}
	r.cancel()
	grace := time.NewTimer(writerGrace)
	defer grace.Stop()
	select {
	case <-r.done:
		return fmt.Errorf("telemetry shutdown deadline expired: %w", ctx.Err())
	case <-grace.C:
		return errors.Join(ctx.Err(), ErrWriterRunning)
	}
}

// writerGrace is how long Close waits for a cancelled writer to return.
const writerGrace = 2 * time.Second

// Done is closed once the writer has terminated.
func (r *Recorder) Done() <-chan struct{} { return r.done }

// Health reports what is known about one trace. Unknown traces are complete
// unless loss tracking overflowed.
func (r *Recorder) Health(traceUID string) (TraceHealth, bool) {
	if r == nil {
		return TraceHealth{}, false
	}
	r.healthMu.Lock()
	defer r.healthMu.Unlock()
	if l, ok := r.health[traceUID]; ok {
		return TraceHealth{Dropped: l.dropped, Failed: l.failed, Abandoned: l.abandoned, Pending: l.pending}, true
	}
	return TraceHealth{}, !r.untracked
}

type lossKind int

const (
	lossDropped lossKind = iota
	lossFailed
	lossAbandoned
)

func (r *Recorder) loss(trace string) *traceLoss {
	l, ok := r.health[trace]
	if ok {
		return l
	}
	if len(r.health) >= maxTrackedTraces {
		r.untracked = true
		return nil
	}
	l = &traceLoss{}
	r.health[trace] = l
	return l
}

func (r *Recorder) markPending(trace string, delta int) {
	r.healthMu.Lock()
	defer r.healthMu.Unlock()
	if l := r.loss(trace); l != nil {
		if delta > 0 {
			l.pending += uint64(delta)
		} else if l.pending > 0 {
			l.pending--
		}
	}
}

func (r *Recorder) markLoss(trace string, kind lossKind) {
	r.healthMu.Lock()
	defer r.healthMu.Unlock()
	l := r.loss(trace)
	if l == nil {
		return
	}
	switch kind {
	case lossDropped:
		l.dropped++
	case lossFailed:
		l.failed++
	case lossAbandoned:
		l.abandoned++
	}
}

// settle records that one accepted fragment is no longer pending, with its fate.
func (r *Recorder) settle(trace string, kind lossKind, persisted bool) {
	r.markPending(trace, -1)
	if persisted {
		r.persisted.Add(1)
		return
	}
	if kind == lossAbandoned {
		r.abandoned.Add(1)
	} else {
		r.failed.Add(1)
	}
	r.markLoss(trace, kind)
}

// lossEvent returns the loss marker to persist with the trace's next fragment
// and a commit func that records it as reported only after it persisted.
func (r *Recorder) lossEvent(batch observability.Batch) (observability.Event, func(), bool) {
	r.healthMu.Lock()
	defer r.healthMu.Unlock()
	l, ok := r.health[batch.Trace.UID]
	if !ok {
		return observability.Event{}, nil, false
	}
	now := [3]uint64{l.dropped, l.failed, l.abandoned}
	if now == l.reported || now == [3]uint64{} {
		return observability.Event{}, nil, false
	}
	event := observability.Event{
		UID:        uid("telemetry-loss", batch.Trace.UID, fmt.Sprint(now)),
		SpanUID:    uid("span", batch.Trace.UID, "root"),
		Name:       LossEventName,
		OccurredAt: time.Now().UTC().Truncate(time.Microsecond),
		Source:     observability.SourceAeRuntime,
		Attributes: map[string]string{
			"dropped": fmt.Sprint(now[0]), "failed": fmt.Sprint(now[1]), "abandoned": fmt.Sprint(now[2]),
		},
	}
	uidTrace := batch.Trace.UID
	return event, func() {
		r.healthMu.Lock()
		defer r.healthMu.Unlock()
		if cur, ok := r.health[uidTrace]; ok {
			cur.reported = now
		}
	}, true
}

func (r *Recorder) Stats() Stats {
	if r == nil {
		return Stats{}
	}
	r.errMu.Lock()
	last := r.lastError
	r.errMu.Unlock()
	submitted, persisted, failed, abandoned := r.submitted.Load(), r.persisted.Load(), r.failed.Load(), r.abandoned.Load()
	var pending uint64
	if settled := persisted + failed + abandoned; submitted > settled {
		pending = submitted - settled
	}
	return Stats{
		Submitted:          submitted,
		Persisted:          persisted,
		Dropped:            r.dropped.Load(),
		Failed:             failed,
		Abandoned:          abandoned,
		Retried:            r.retried.Load(),
		ConflictingReplays: r.conflicting.Load(),
		Pending:            pending,
		Queued:             len(r.queue),
		LastError:          last,
	}
}

func (r *Recorder) run() {
	defer close(r.done)
	// The timer runs only while a submission waits, so an idle recorder never
	// wakes up.
	timer := time.NewTimer(r.cfg.FlushInterval)
	timer.Stop()
	defer timer.Stop()
	var pending []observability.Batch
	rows := 0
	flush := func() {
		timer.Stop()
		r.write(pending)
		pending, rows = nil, 0
	}
	for {
		select {
		case it, ok := <-r.queue:
			if !ok {
				flush()
				return
			}
			if it.barrier != nil {
				flush()
				close(it.barrier)
				continue
			}
			pending = append(pending, it.batch)
			rows += batchRows(it.batch)
			if rows >= r.cfg.BatchRows {
				flush()
			} else if len(pending) == 1 {
				timer.Reset(r.cfg.FlushInterval)
			}
		case <-timer.C:
			flush()
		}
	}
}

func batchRows(b observability.Batch) int {
	return 1 + len(b.Spans) + len(b.Events) + len(b.Usage) + len(b.Context) + len(b.Configurations) +
		len(b.Budgets) + len(b.Agents) + len(b.Turns) + len(b.Knowledge) + len(b.Acceptance) +
		len(b.Delivery) + len(b.SpanOutcomes)
}

// write merges consecutive fragments of one trace, preserving order so parents
// precede children, and falls back to per-fragment writes to isolate a bad one.
// Every fragment is settled exactly once: persisted, failed or abandoned.
func (r *Recorder) write(pending []observability.Batch) {
	for _, group := range merge(pending) {
		if r.runCtx.Err() != nil {
			r.abandon(group.parts)
			continue
		}
		if len(group.parts) > 1 {
			if err := r.attempt(group.merged); err == nil {
				for _, part := range group.parts {
					r.settle(part.Trace.UID, 0, true)
				}
				continue
			}
		}
		for i, part := range group.parts {
			err := r.withRetry(part)
			if err != nil && r.runCtx.Err() != nil {
				r.abandon(group.parts[i:])
				break
			}
			if errors.Is(err, observability.ErrConflictingReplay) && providerRecord(part) {
				// Same deterministic UID, different content. A restarted
				// process resolving another parent looks the same as a
				// genuinely conflicting payload, so it stays visible as an
				// anomaly. Retrying cannot change the outcome.
				r.markPending(part.Trace.UID, -1)
				r.conflicting.Add(1)
				r.remember(err)
				continue
			}
			if err != nil {
				r.cfg.Log.Error(err, "telemetry fragment not persisted", "trace", part.Trace.UID)
				r.settle(part.Trace.UID, lossFailed, false)
				r.remember(err)
				continue
			}
			r.settle(part.Trace.UID, 0, true)
		}
	}
}

// providerRecord reports whether a fragment holds only provider-sourced spans
// and events (with their outcomes), the records a harness can redeliver.
// Runtime records never qualify: their conflicts stay failures.
func providerRecord(b observability.Batch) bool {
	if len(b.Spans)+len(b.Events) == 0 || len(b.Usage)+len(b.Context)+len(b.Configurations)+len(b.Budgets)+
		len(b.Agents)+len(b.Turns)+len(b.Knowledge)+len(b.Acceptance)+len(b.Delivery) > 0 {
		return false
	}
	for _, span := range b.Spans {
		if span.Source != observability.SourceNativeHarness {
			return false
		}
	}
	for _, event := range b.Events {
		if event.Source != observability.SourceNativeHarness {
			return false
		}
	}
	return true
}

func (r *Recorder) abandon(parts []observability.Batch) {
	for _, part := range parts {
		r.settle(part.Trace.UID, lossAbandoned, false)
	}
}

// withRetry stops as soon as the writer is cancelled, including mid-backoff.
func (r *Recorder) withRetry(batch observability.Batch) (err error) {
	for attempt := 0; attempt <= r.cfg.Retries; attempt++ {
		if attempt > 0 {
			r.retried.Add(1)
			timer := time.NewTimer(r.cfg.RetryBackoff * time.Duration(attempt))
			select {
			case <-timer.C:
			case <-r.runCtx.Done():
				timer.Stop()
				return r.runCtx.Err()
			}
		}
		if err = r.attempt(batch); err == nil || errors.Is(err, observability.ErrConflictingReplay) {
			return err // a conflicting replay is permanent; retrying cannot change it
		}
		if r.runCtx.Err() != nil {
			return err
		}
	}
	return err
}

// attempt is one bounded persistence try. Its context derives from the
// writer's lifetime: a normal shutdown still drains (runCtx is only cancelled
// once Close gives up), and a cancelled writer stops mid-write.
func (r *Recorder) attempt(batch observability.Batch) error {
	ctx, cancel := context.WithTimeout(r.runCtx, r.cfg.WriteTimeout)
	defer cancel()
	event, commit, lost := r.lossEvent(batch)
	if lost {
		batch.Events = append(append([]observability.Event(nil), batch.Events...), event)
	}
	if err := r.sink.Ingest(ctx, batch); err != nil {
		return err
	}
	if lost {
		commit()
	}
	return nil
}

func (r *Recorder) remember(err error) {
	text := err.Error()
	if len(text) > 200 {
		text = text[:200]
	}
	r.errMu.Lock()
	r.lastError = text
	r.errMu.Unlock()
}

type group struct {
	merged observability.Batch
	parts  []observability.Batch
}

func merge(pending []observability.Batch) []group {
	var groups []group
	index := map[string]int{}
	for _, b := range pending {
		if i, ok := index[b.Trace.UID]; ok && reflect.DeepEqual(groups[i].merged.Trace, b.Trace) {
			g := &groups[i]
			g.parts = append(g.parts, b)
			g.merged = appendBatch(g.merged, b)
			continue
		}
		index[b.Trace.UID] = len(groups)
		groups = append(groups, group{merged: b, parts: []observability.Batch{b}})
	}
	return groups
}

func appendBatch(a, b observability.Batch) observability.Batch {
	a.Agents = append(append([]observability.TraceAgent(nil), a.Agents...), b.Agents...)
	a.Spans = append(append([]observability.Span(nil), a.Spans...), b.Spans...)
	a.Turns = append(append([]observability.AgentTurn(nil), a.Turns...), b.Turns...)
	a.Events = append(append([]observability.Event(nil), a.Events...), b.Events...)
	a.Usage = append(append([]observability.SpanUsage(nil), a.Usage...), b.Usage...)
	a.Context = append(append([]observability.ContextComponent(nil), a.Context...), b.Context...)
	a.Knowledge = append(append([]observability.KnowledgeAccess(nil), a.Knowledge...), b.Knowledge...)
	a.Acceptance = append(append([]observability.AcceptanceEvidence(nil), a.Acceptance...), b.Acceptance...)
	a.Delivery = append(append([]observability.DeliveryArtifact(nil), a.Delivery...), b.Delivery...)
	a.Configurations = append(append([]observability.ConfigurationSnapshot(nil), a.Configurations...), b.Configurations...)
	a.Budgets = append(append([]observability.BudgetSnapshot(nil), a.Budgets...), b.Budgets...)
	a.SpanOutcomes = append(append([]observability.SpanOutcome(nil), a.SpanOutcomes...), b.SpanOutcomes...)
	if b.TraceOutcome != nil {
		a.TraceOutcome = b.TraceOutcome
	}
	return a
}

// maxRegisteredAttempts bounds the trace IDs provider telemetry can correlate to.
const maxRegisteredAttempts = 256

func (r *Recorder) register(a *Attempt) {
	r.attemptsMu.Lock()
	defer r.attemptsMu.Unlock()
	if _, ok := r.attempts[a.trace.TraceID]; !ok {
		r.attemptLRU = append(r.attemptLRU, a.trace.TraceID)
		if len(r.attemptLRU) > maxRegisteredAttempts {
			delete(r.attempts, r.attemptLRU[0])
			r.attemptLRU = r.attemptLRU[1:]
		}
	}
	r.attempts[a.trace.TraceID] = a
}

// attemptFor resolves a W3C trace ID to the attempt that issued it.
func (r *Recorder) attemptFor(traceID string) *Attempt {
	r.attemptsMu.Lock()
	defer r.attemptsMu.Unlock()
	return r.attempts[traceID]
}

// sessionBinding ties a native session to the span of the turn that started or
// resumed it, so provider telemetry that names only the session still lands
// under the right turn.
type sessionBinding struct {
	attempt   *Attempt
	span      *Span
	ambiguous bool
}

// bindSession only permits session fallback while it identifies one turn.
// A reused session has no turn marker, and delayed records may name either turn.
func (r *Recorder) bindSession(sessionID string, a *Attempt, span *Span) {
	r.attemptsMu.Lock()
	defer r.attemptsMu.Unlock()
	if r.sessions == nil {
		r.sessions = map[string]sessionBinding{}
	}
	if _, ok := r.sessions[sessionID]; !ok {
		r.sessionLRU = append(r.sessionLRU, sessionID)
		if len(r.sessionLRU) > maxRegisteredAttempts {
			delete(r.sessions, r.sessionLRU[0])
			r.sessionLRU = r.sessionLRU[1:]
		}
	}
	if prior, ok := r.sessions[sessionID]; ok {
		if prior.span != span || prior.attempt != a {
			prior.ambiguous = true
			r.sessions[sessionID] = prior
		}
		return
	}
	r.sessions[sessionID] = sessionBinding{attempt: a, span: span}
}

// sessionFor resolves a native session ID to its attempt and turn span.
func (r *Recorder) sessionFor(sessionID string) (sessionBinding, bool) {
	r.attemptsMu.Lock()
	defer r.attemptsMu.Unlock()
	b, ok := r.sessions[sessionID]
	return b, ok && !b.ambiguous
}
