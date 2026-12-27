package tracing

import (
	"context"
	"crypto/sha256"
	"fmt"
	observability "github.com/anvh2/agentic-engineering/app/api/observability"
	"maps"
	"strconv"
	"strings"
	"sync"
	"time"
)

type AttemptInfo struct {
	ProjectID     int64
	IssueID       int64
	AttemptID     int64
	AttemptNumber int
	Name          string
	StartedAt     time.Time
}

type Attempt struct {
	recorder *Recorder
	trace    observability.Trace

	mu        sync.Mutex
	counters  map[string]int
	ordinals  map[string]int
	root      *Span
	finished  bool
	parents   map[string]*Span
	sent      map[string]uint64
	sentOrder []sentEntry
	sentSeq   uint64
	budgets   map[string]*budgetRecord
	spans     map[string]*Span
	epoch     string
	resumed   bool
}

type Span struct {
	attempt *Attempt
	uid     string
	parent  string
	started time.Time
	ended   bool
	kind    string
}

func (s *Span) UID() string {
	if s == nil {
		return ""
	}
	return s.uid
}

func (r *Recorder) Begin(info AttemptInfo) *Attempt {
	if r == nil {
		return nil
	}
	if info.StartedAt.IsZero() {
		info.StartedAt = time.Now()
	}
	sum := sha256.Sum256([]byte("trace|" + strconv.FormatInt(info.AttemptID, 10)))
	var existing *observability.ResumePoint
	if lookup, ok := r.sink.(Lookup); ok {
		ctx, cancel := context.WithTimeout(r.runCtx, 2*time.Second)
		point, found, err := lookup.FindAttempt(ctx, info.AttemptID)
		cancel()
		if err == nil && found {
			existing = &point
		}
	}
	a := &Attempt{
		recorder: r,
		trace: observability.Trace{
			UID:           uid("trace", strconv.FormatInt(info.AttemptID, 10)),
			TraceID:       fmt.Sprintf("%x", sum[:16]),
			ProjectID:     info.ProjectID,
			IssueID:       info.IssueID,
			AttemptID:     info.AttemptID,
			AttemptNumber: info.AttemptNumber,
			Name:          clean(info.Name, "Execution"),
			Status:        observability.TraceStatusRunning,
			StartedAt:     info.StartedAt.UTC().Truncate(time.Microsecond),
		},
		counters: map[string]int{},
		ordinals: map[string]int{},
		spans:    map[string]*Span{},
		parents:  map[string]*Span{},
		sent:     map[string]uint64{},
		budgets:  map[string]*budgetRecord{},
	}
	if existing != nil {
		a.trace, a.resumed, a.epoch = existing.Trace, true, strconv.FormatInt(time.Now().UnixNano(), 36)
		maps.Copy(a.ordinals, existing.Ordinals)
	}
	r.register(a)
	a.root = &Span{
		attempt: a,
		uid:     uid("span", a.trace.UID, "root"),
		started: a.trace.StartedAt,
		kind:    "EXECUTION",
	}
	a.submit(observability.Batch{
		Spans: []observability.Span{{
			UID:       a.root.uid,
			Name:      "execution",
			Kind:      "EXECUTION",
			Status:    observability.SpanStatusRunning,
			Source:    observability.SourceAeRuntime,
			StartedAt: a.trace.StartedAt,
		}},
	})
	return a
}

func (a *Attempt) TraceUID() string {
	if a == nil {
		return ""
	}
	return a.trace.UID
}

func (a *Attempt) Traceparent(span *Span) string {
	if a == nil || span == nil || a.trace.TraceID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("span|" + span.uid))
	spanID := fmt.Sprintf("%x", sum[:8])
	a.mu.Lock()
	a.parents[spanID] = span
	a.mu.Unlock()
	return fmt.Sprintf("00-%s-%s-01", a.trace.TraceID, spanID)
}

func (a *Attempt) BindSession(span *Span, sessionID string) {
	if a == nil || span == nil || a.recorder == nil || sessionID == "" || len(sessionID) > 128 || !identifier(sessionID) {
		return
	}
	a.recorder.bindSession(sessionID, a, span)
}

func (a *Attempt) TraceID() string {
	if a == nil {
		return ""
	}
	return a.trace.TraceID
}

func (a *Attempt) Root() *Span {
	if a == nil {
		return nil
	}
	return a.root
}

func (a *Attempt) submit(b observability.Batch) {
	b.Trace = a.trace
	a.recorder.Submit(b)
}

func (a *Attempt) Start(parent *Span, kind, name string, source observability.Source, key string, attrs map[string]string) *Span {
	if a == nil {
		return nil
	}
	if key == "" {
		a.mu.Lock()
		a.counters[name]++
		key = name + "#" + strconv.Itoa(a.counters[name])
		a.mu.Unlock()
	}
	spanUID := uid("span", a.trace.UID, a.epoch, key)
	a.mu.Lock()
	if existing, ok := a.spans[spanUID]; ok {
		a.mu.Unlock()
		return existing
	}
	span := &Span{attempt: a, uid: spanUID, started: time.Now().UTC(), kind: kind}
	a.spans[spanUID] = span
	a.mu.Unlock()
	if parent != nil {
		span.parent = parent.uid
	}
	a.submit(observability.Batch{
		Spans: []observability.Span{{
			UID:        span.uid,
			ParentUID:  span.parent,
			Name:       clean(name, "operation"),
			Kind:       kind,
			Status:     observability.SpanStatusRunning,
			Source:     source,
			StartedAt:  span.started,
			Attributes: attrs,
		}},
	})
	return span
}

// Past records a step that already ended, which the runtime learned of after
// it. The key makes a second record of the same step do nothing.
func (a *Attempt) Past(parent *Span, kind, name, key string, started time.Time, took time.Duration, status observability.SpanStatus, attrs map[string]string) *Span {
	if a == nil {
		return nil
	}
	started, ms := started.UTC(), took.Milliseconds()
	span := &Span{
		attempt: a,
		uid:     uid("span", a.trace.UID, a.epoch, key),
		started: started,
		kind:    kind,
		ended:   true,
	}
	if parent != nil {
		span.parent = parent.uid
	}
	if !a.once(span.uid) {
		return span
	}
	a.submit(observability.Batch{
		Spans: []observability.Span{{
			UID:        span.uid,
			ParentUID:  span.parent,
			Name:       clean(name, "operation"),
			Kind:       kind,
			Status:     observability.SpanStatusRunning,
			Source:     observability.SourceAeRuntime,
			StartedAt:  started,
			Attributes: attrs,
		}},
		SpanOutcomes: []observability.SpanOutcome{{
			SpanUID:    span.uid,
			Status:     status,
			EndedAt:    started.Add(took),
			DurationMS: &ms,
		}},
	})
	return span
}

func (s *Span) End(status observability.SpanStatus, attrs map[string]string) {
	if s == nil {
		return
	}
	a := s.attempt
	a.mu.Lock()
	if s.ended {
		a.mu.Unlock()
		return
	}
	s.ended = true
	a.mu.Unlock()
	ended := time.Now().UTC()
	ms := ended.Sub(s.started).Milliseconds()
	if ms < 0 {
		ms = 0
	}
	a.submit(observability.Batch{
		SpanOutcomes: []observability.SpanOutcome{{
			SpanUID:    s.uid,
			Status:     status,
			EndedAt:    ended,
			DurationMS: &ms,
			Attributes: attrs,
		}},
	})
}

func (s *Span) Event(name string, attrs map[string]string) {
	if s == nil {
		return
	}
	a := s.attempt
	a.mu.Lock()
	a.counters["event|"+s.uid+"|"+name]++
	n := a.counters["event|"+s.uid+"|"+name]
	a.mu.Unlock()
	a.submit(observability.Batch{
		Events: []observability.Event{{
			UID:        uid("event", s.uid, name, strconv.Itoa(n)),
			SpanUID:    s.uid,
			Name:       clean(name, "event"),
			OccurredAt: time.Now().UTC(),
			Source:     observability.SourceAeRuntime,
			Attributes: attrs,
		}},
	})
}

func (s *Span) EventOnce(name, key string, attrs map[string]string) {
	if s == nil {
		return
	}
	if key == "" {
		s.Event(name, attrs)
		return
	}
	a := s.attempt
	id := uid("event", s.uid, name, "native", key)
	if !a.once(id) {
		return
	}
	a.submit(observability.Batch{
		Events: []observability.Event{{
			UID:        id,
			SpanUID:    s.uid,
			Name:       clean(name, "event"),
			OccurredAt: time.Now().UTC(),
			Source:     observability.SourceAeRuntime,
			Attributes: attrs,
		}},
	})
}

func (a *Attempt) Ordinal(turnKey string) int {
	if a == nil {
		return 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ordinal, seen := a.ordinals[turnKey]
	if !seen {
		ordinal = len(a.ordinals) + 1
		a.ordinals[turnKey] = ordinal
	}
	return ordinal
}

func (a *Attempt) Context(span *Span, c observability.ContextComponent) string {
	if a == nil {
		return ""
	}
	c.UID = uid("context", span.UID(), c.ComponentKey, string(c.Action))
	c.SpanUID = span.UID()
	if c.Source == "" {
		c.Source = observability.SourceAeRuntime
	}
	if c.OccurredAt.IsZero() {
		c.OccurredAt = time.Now().UTC()
	}
	c.SelectionReason = clean(c.SelectionReason, "")
	if a.once(c.UID) {
		a.submit(observability.Batch{Context: []observability.ContextComponent{c}})
	}
	return c.UID
}

func (a *Attempt) Usage(modelSpan *Span, u observability.SpanUsage) {
	if a == nil || modelSpan == nil {
		return
	}
	u.UID = uid("usage", modelSpan.uid)
	u.SpanUID = modelSpan.uid
	if u.ObservedAt.IsZero() {
		u.ObservedAt = time.Now().UTC()
	}
	if u.CostMicroUSD == nil {
		u.CostKind = observability.CostKindUnknown
	}
	if a.once(u.UID) {
		a.submit(observability.Batch{Usage: []observability.SpanUsage{u}})
	}
}

func (a *Attempt) Configuration(fingerprint string, metadata map[string]string) {
	if a == nil || fingerprint == "" || a.resumed {
		return
	}
	a.submit(observability.Batch{
		Configurations: []observability.ConfigurationSnapshot{{
			UID:         uid("config", a.trace.UID, fingerprint),
			Fingerprint: fingerprint,
			Metadata:    metadata,
			CapturedAt:  time.Now().UTC(),
		}},
	})
}

type budgetRecord struct {
	snapshot observability.BudgetSnapshot
	accepted bool
}

func (a *Attempt) Budget(key string, limitMicroUSD, knownSpendMicroUSD *int64, coverage observability.CoverageStatus) {
	if a == nil || a.resumed {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	record := a.budgets[key]
	if record == nil {
		record = &budgetRecord{
			snapshot: observability.BudgetSnapshot{
				UID:                uid("budget", a.trace.UID, key),
				Currency:           "USD",
				LimitMicroUSD:      copyAmount(limitMicroUSD),
				KnownSpendMicroUSD: copyAmount(knownSpendMicroUSD),
				CoverageStatus:     coverage,
				RecordedAt:         time.Now().UTC(),
			},
		}
		a.budgets[key] = record
	}
	a.submitBudgetLocked(record)
}

func (a *Attempt) RetryBudget(key string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if record := a.budgets[key]; record != nil {
		a.submitBudgetLocked(record)
	}
}

func (a *Attempt) submitBudgetLocked(record *budgetRecord) {
	if !record.accepted {
		record.accepted = a.recorder.Submit(observability.Batch{Trace: a.trace, Budgets: []observability.BudgetSnapshot{record.snapshot}})
	}
}

func copyAmount(value *int64) *int64 {
	if value == nil {
		return nil
	}
	amount := *value
	return &amount
}

func (a *Attempt) Finish(status observability.TraceStatus) {
	if a == nil {
		return
	}
	a.mu.Lock()
	if a.finished {
		a.mu.Unlock()
		return
	}
	a.finished = true
	a.mu.Unlock()
	span := observability.SpanStatusSucceeded
	switch status {
	case observability.TraceStatusFailed:
		span = observability.SpanStatusFailed
	case observability.TraceStatusStopped:
		span = observability.SpanStatusStopped
	case observability.TraceStatusInterrupted:
		span = observability.SpanStatusUnavailable
	}
	a.root.End(span, nil)
	a.submit(observability.Batch{
		TraceOutcome: &observability.TraceOutcome{
			Status:  status,
			EndedAt: time.Now().UTC(),
		},
	})
}

func uid(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	b := sum[:16]
	b[6] = b[6]&0x0f | 0x50
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func clean(value, fallback string) string {
	value = strings.Join(strings.Fields(value), " ")
	if len(value) > 200 {
		value = value[:200]
	}
	if value == "" {
		return fallback
	}
	return value
}

func Fingerprint(parts ...string) []byte {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return sum[:]
}

func (a *Attempt) once(uid string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sent[uid] != 0 {
		return false
	}
	a.sentSeq++
	a.sent[uid] = a.sentSeq
	a.sentOrder = append(a.sentOrder, sentEntry{uid, a.sentSeq})
	const recentUIDs = 512
	for len(a.sentOrder) > recentUIDs {
		old := a.sentOrder[0]
		a.sentOrder = a.sentOrder[1:]
		if a.sent[old.uid] == old.seq {
			delete(a.sent, old.uid)
		}
	}
	return true
}

type sentEntry struct {
	uid string
	seq uint64
}
