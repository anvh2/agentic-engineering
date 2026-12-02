// Package tracing records execution telemetry without ever blocking, or
// failing, the execution it observes. SQLite stays authoritative for lifecycle
// and budgets; this package feeds the analytical store only.
package tracing

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models/observability"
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
	Retried   uint64
	Queued    int
	LastError string
}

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

	submitted, persisted, dropped, failed, retried atomic.Uint64
	errMu                                          sync.Mutex
	lastError                                      string
}

func New(sink Sink, cfg Config) (*Recorder, error) {
	if sink == nil {
		return nil, errors.New("telemetry sink is required")
	}
	cfg = cfg.withDefaults()
	r := &Recorder{sink: sink, cfg: cfg, queue: make(chan item, cfg.QueueSize), done: make(chan struct{})}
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
		return false
	}
	select {
	case r.queue <- item{batch: batch}:
		r.submitted.Add(1)
		return true
	default:
		r.dropped.Add(1)
		return false
	}
}

// Flush waits until every fragment submitted before it was attempted.
func (r *Recorder) Flush(ctx context.Context) error {
	if r == nil {
		return nil
	}
	barrier := make(chan struct{})
	r.mu.RLock()
	if r.closed {
		r.mu.RUnlock()
		return nil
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
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close stops accepting fragments, drains the queue and waits for the writer.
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
		return ctx.Err()
	}
}

func (r *Recorder) Stats() Stats {
	if r == nil {
		return Stats{}
	}
	r.errMu.Lock()
	last := r.lastError
	r.errMu.Unlock()
	return Stats{
		Submitted: r.submitted.Load(), Persisted: r.persisted.Load(), Dropped: r.dropped.Load(),
		Failed: r.failed.Load(), Retried: r.retried.Load(), Queued: len(r.queue), LastError: last,
	}
}

func (r *Recorder) run() {
	defer close(r.done)
	ticker := time.NewTicker(r.cfg.FlushInterval)
	defer ticker.Stop()
	var pending []observability.Batch
	rows := 0
	flush := func() {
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
			}
		case <-ticker.C:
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
func (r *Recorder) write(pending []observability.Batch) {
	for _, group := range merge(pending) {
		if len(group.parts) > 1 {
			if err := r.attempt(group.merged); err == nil {
				r.persisted.Add(uint64(len(group.parts)))
				continue
			}
		}
		for _, part := range group.parts {
			if err := r.withRetry(part); err != nil {
				r.failed.Add(1)
				r.remember(err)
				continue
			}
			r.persisted.Add(1)
		}
	}
}

func (r *Recorder) withRetry(batch observability.Batch) (err error) {
	for attempt := 0; attempt <= r.cfg.Retries; attempt++ {
		if attempt > 0 {
			r.retried.Add(1)
			time.Sleep(r.cfg.RetryBackoff * time.Duration(attempt))
		}
		if err = r.attempt(batch); err == nil {
			return nil
		}
	}
	return err
}

func (r *Recorder) attempt(batch observability.Batch) error {
	// Shutdown must still flush, so the write is bound by its own deadline only.
	ctx, cancel := context.WithTimeout(context.Background(), r.cfg.WriteTimeout)
	defer cancel()
	return r.sink.Ingest(ctx, batch)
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
	a.Usage = append(append([]observability.Usage(nil), a.Usage...), b.Usage...)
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
