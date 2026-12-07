package tracing

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models/observability"
)

// AttemptInfo identifies one execution attempt by its business IDs. The trace
// is keyed by (ExecutionUID, Attempt), so a replayed start maps to the same
// trace and a retry gets a new one.
type AttemptInfo struct {
	ProjectUID   string
	IssueUID     string
	ExecutionUID string
	Attempt      int
	Name         string
	StartedAt    time.Time
}

// Attempt accumulates observations for one trace. Every method is safe on a
// nil receiver, so callers never branch on whether tracing is enabled.
type Attempt struct {
	recorder *Recorder
	trace    observability.Trace

	mu        sync.Mutex
	counters  map[string]int
	agents    map[string]string // agent UID -> snapshot UID
	turns     map[string]int    // snapshot UID -> last ordinal
	ordinals  map[string]int    // turn key -> assigned ordinal, so a replay keeps it
	root      *Span
	finished  bool
	parents   map[string]*Span  // W3C span ID -> span, for every traceparent handed out
	sent      map[string]uint64 // recent UIDs; DuckDB is the durable dedup boundary
	sentOrder []sentEntry
	sentSeq   uint64
	budgets   map[string]*budgetRecord // by budget key
	spans     map[string]*Span         // by UID: starting a key twice returns the first span
	epoch     string                   // separates keys written by a resumed process from earlier ones
	resumed   bool
}

// Span is one operation. End is idempotent.
type Span struct {
	attempt *Attempt
	uid     string
	parent  string
	started time.Time
	ended   bool
	kind    string
}

// UID returns the stable public span ID, or "" for a nil span.
func (s *Span) UID() string {
	if s == nil {
		return ""
	}
	return s.uid
}

// Begin records the trace anchor and its root span. It returns nil when
// tracing is disabled.
func (r *Recorder) Begin(info AttemptInfo) *Attempt {
	if r == nil {
		return nil
	}
	if info.StartedAt.IsZero() {
		info.StartedAt = time.Now()
	}
	sum := sha256.Sum256([]byte("trace|" + info.ExecutionUID + "|" + strconv.Itoa(info.Attempt)))
	var existing *observability.ResumePoint
	if lookup, ok := r.sink.(Lookup); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		point, found, err := lookup.FindAttempt(ctx, info.ExecutionUID, info.Attempt)
		cancel()
		if err == nil && found {
			existing = &point
		}
	}
	a := &Attempt{
		recorder: r,
		trace: observability.Trace{
			UID:          uid("trace", info.ExecutionUID, strconv.Itoa(info.Attempt)),
			TraceID:      fmt.Sprintf("%x", sum[:16]),
			ProjectUID:   info.ProjectUID,
			IssueUID:     info.IssueUID,
			ExecutionUID: info.ExecutionUID,
			Attempt:      info.Attempt,
			Name:         clean(info.Name, "Execution"),
			Status:       observability.TraceStatusRunning,
			// DuckDB keeps microseconds; the anchor must round-trip for replay.
			StartedAt: info.StartedAt.UTC().Truncate(time.Microsecond),
		},
		counters: map[string]int{}, agents: map[string]string{}, turns: map[string]int{}, ordinals: map[string]int{}, spans: map[string]*Span{}, parents: map[string]*Span{}, sent: map[string]uint64{}, budgets: map[string]*budgetRecord{},
	}
	if existing != nil {
		a.trace, a.resumed, a.epoch = existing.Trace, true, strconv.FormatInt(time.Now().UnixNano(), 36)
		for k, v := range existing.Agents {
			a.agents[k] = v
		}
		for k, v := range existing.Ordinals {
			a.turns[k] = v
		}
	}
	r.register(a)
	// The root span is deterministic so a resumed process adopts the original.
	a.root = &Span{attempt: a, uid: uid("span", a.trace.UID, "root"), started: a.trace.StartedAt, kind: "EXECUTION"}
	a.submit(observability.Batch{Spans: []observability.Span{{
		UID: a.root.uid, Name: "execution", Kind: "EXECUTION", Status: observability.SpanStatusRunning,
		Source: observability.SourceAeRuntime, StartedAt: a.trace.StartedAt,
	}}})
	return a
}

// TraceUID returns the public trace ID ("" when disabled).
func (a *Attempt) TraceUID() string {
	if a == nil {
		return ""
	}
	return a.trace.UID
}

// Traceparent returns the W3C trace context that names span as the parent of
// work started under it, or "" when tracing is disabled. The span ID is the
// first 8 bytes of a hash of the public span UID, so it is stable across replays.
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

// BindSession declares that provider telemetry naming sessionID belongs under
// span. It is the fallback for providers that export a session identifier but
// no W3C trace context; telemetry that carries a trace ID is still correlated
// by that ID first. Safe on a nil attempt or span, and ignored for an ID that
// is not identifier-safe.
func (a *Attempt) BindSession(span *Span, sessionID string) {
	if a == nil || span == nil || a.recorder == nil || sessionID == "" || len(sessionID) > 128 || !identifier(sessionID) {
		return
	}
	a.recorder.bindSession(sessionID, a, span)
}

// TraceID returns the W3C trace ID ("" when disabled).
func (a *Attempt) TraceID() string {
	if a == nil {
		return ""
	}
	return a.trace.TraceID
}

// Root returns the attempt's root span.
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

// Start opens a span. key makes the span UID stable across replays; when empty
// a per-name sequence number keeps sibling spans distinct.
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
	a.submit(observability.Batch{Spans: []observability.Span{{
		UID: span.uid, ParentUID: span.parent, Name: clean(name, "operation"), Kind: kind,
		Status: observability.SpanStatusRunning, Source: source, StartedAt: span.started, Attributes: attrs,
	}}})
	return span
}

// End finalizes the span once. Later calls are ignored.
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
	a.submit(observability.Batch{SpanOutcomes: []observability.SpanOutcome{{
		UID: uid("outcome", s.uid), SpanUID: s.uid, Status: status, EndedAt: ended, DurationMS: &ms, Attributes: attrs,
	}}})
}

// Event attaches a diagnostic marker. Names must not carry prompts or output.
func (s *Span) Event(name string, attrs map[string]string) {
	if s == nil {
		return
	}
	a := s.attempt
	a.mu.Lock()
	a.counters["event|"+s.uid+"|"+name]++
	n := a.counters["event|"+s.uid+"|"+name]
	a.mu.Unlock()
	a.submit(observability.Batch{Events: []observability.Event{{
		UID: uid("event", s.uid, name, strconv.Itoa(n)), SpanUID: s.uid, Name: clean(name, "event"),
		OccurredAt: time.Now().UTC(), Source: observability.SourceAeRuntime, Attributes: attrs,
	}}})
}

// EventOnce records a native observation identified by key, a provider
// message or tool-use ID. Its UID derives from the span, name and key, so the
// same observation submitted again is one stored row: the trace store's UID
// uniqueness is the durable dedup boundary, and the span scopes it to one turn.
// An empty key falls back to an ordinary event.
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
	a.submit(observability.Batch{Events: []observability.Event{{
		UID: id, SpanUID: s.uid, Name: clean(name, "event"),
		OccurredAt: time.Now().UTC(), Source: observability.SourceAeRuntime, Attributes: attrs,
	}}})
}

// Agent registers the participant snapshot once and returns its trace UID.
func (a *Attempt) Agent(agentUID, role, harness string) string {
	if a == nil {
		return ""
	}
	a.mu.Lock()
	snapshot, ok := a.agents[agentUID]
	if !ok {
		snapshot = uid("agent", a.trace.UID, agentUID)
		a.agents[agentUID] = snapshot
	}
	a.mu.Unlock()
	if !ok {
		a.submit(observability.Batch{Agents: []observability.TraceAgent{{
			UID: snapshot, AgentUID: agentUID, Role: enumish(role), Harness: enumish(harness), CapturedAt: time.Now().UTC(),
		}}})
	}
	return snapshot
}

// Turn records a finished agent turn on its span and returns the turn UID.
func (a *Attempt) Turn(span *Span, agentSnapshot, turnKey, phase string, status observability.TurnStatus, startedAt time.Time) string {
	if a == nil || span == nil || agentSnapshot == "" {
		return ""
	}
	a.mu.Lock()
	ordinal, seen := a.ordinals[turnKey]
	if !seen {
		a.turns[agentSnapshot]++
		ordinal = a.turns[agentSnapshot]
		a.ordinals[turnKey] = ordinal
	}
	a.mu.Unlock()
	ended := time.Now().UTC()
	turn := observability.AgentTurn{
		UID: uid("turn", a.trace.UID, a.epoch, turnKey), TraceAgentUID: agentSnapshot, SpanUID: span.uid,
		Ordinal: ordinal, Phase: enumish(phase), Status: status, StartedAt: startedAt.UTC(), EndedAt: &ended,
	}
	if a.once(turn.UID) {
		a.submit(observability.Batch{Turns: []observability.AgentTurn{turn}})
	}
	return turn.UID
}

// Context records availability, selection, injection or retrieval evidence and
// returns the component UID so a turn can reference it.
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

// KnowledgeAccess links a turn to observed context evidence.
func (a *Attempt) KnowledgeAccess(turnUID, componentUID string) {
	if a == nil || turnUID == "" || componentUID == "" {
		return
	}
	if !a.once(uid("access", turnUID, componentUID)) {
		return
	}
	a.submit(observability.Batch{Knowledge: []observability.KnowledgeAccess{{
		UID: uid("access", turnUID, componentUID), AgentTurnUID: turnUID, ContextComponentUID: componentUID, OccurredAt: time.Now().UTC(),
	}}})
}

// Usage attaches provider-reported usage to a MODEL span (one per turn and
// model). Nil measurements stay unknown; unpriced usage is UNAVAILABLE cost.
func (a *Attempt) Usage(modelSpan *Span, u observability.Usage) {
	if a == nil || modelSpan == nil {
		return
	}
	u.UID = uid("usage", modelSpan.uid)
	u.SpanUID = modelSpan.uid
	if u.ObservedAt.IsZero() {
		u.ObservedAt = time.Now().UTC()
	}
	if u.CostMicroUSD == nil {
		u.CostKind = observability.CostKindUnavailable
	}
	if a.once(u.UID) {
		a.submit(observability.Batch{Usage: []observability.Usage{u}})
	}
}

// Acceptance records an observed criterion verdict (not approval state).
func (a *Attempt) Acceptance(span *Span, criterion string, verdict observability.AcceptanceVerdict, ref string) {
	if a == nil {
		return
	}
	if !a.once(uid("acceptance", a.trace.UID, criterion, span.UID(), string(verdict))) {
		return
	}
	a.submit(observability.Batch{Acceptance: []observability.AcceptanceEvidence{{
		UID: uid("acceptance", a.trace.UID, criterion, span.UID(), string(verdict)), SpanUID: span.UID(),
		CriterionKey: clean(criterion, "criterion"), Verdict: verdict, EvidenceRef: clean(ref, ""), ObservedAt: time.Now().UTC(),
	}}})
}

// Delivery records a sanitized artifact reference.
func (a *Attempt) Delivery(span *Span, kind observability.ArtifactKind, ref string) {
	if a == nil || strings.TrimSpace(ref) == "" {
		return
	}
	if !a.once(uid("delivery", a.trace.UID, span.UID(), string(kind), ref)) {
		return
	}
	a.submit(observability.Batch{Delivery: []observability.DeliveryArtifact{{
		UID: uid("delivery", a.trace.UID, span.UID(), string(kind), ref), SpanUID: span.UID(),
		Kind: kind, ArtifactRef: clean(ref, "artifact"), ObservedAt: time.Now().UTC(),
	}}})
}

// Configuration records a sanitized configuration fingerprint.
func (a *Attempt) Configuration(fingerprint string, metadata map[string]string) {
	if a == nil || fingerprint == "" || a.resumed {
		return
	}
	a.submit(observability.Batch{Configurations: []observability.ConfigurationSnapshot{{
		UID: uid("config", a.trace.UID, fingerprint), Fingerprint: fingerprint, Metadata: metadata, CapturedAt: time.Now().UTC(),
	}}})
}

// budgetRecord is the one snapshot of a budget key. It is kept so that a refused
// submission can be repeated with the same UID, timestamp and values.
type budgetRecord struct {
	snapshot observability.BudgetSnapshot
	accepted bool // the recorder queued it; persistence retries are its job
}

// Budget records the historical budget view; it never enforces anything. The
// first snapshot of a key is the record: a later run of the same attempt must
// not take another, because the same UID with another timestamp or limit is a
// conflicting write that the store rejects. A later call submits that first
// snapshot again only if the recorder refused it.
func (a *Attempt) Budget(key string, limitMicroUSD, knownSpendMicroUSD *int64, coverage observability.CoverageStatus) {
	if a == nil || a.resumed {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	record := a.budgets[key]
	if record == nil {
		record = &budgetRecord{snapshot: observability.BudgetSnapshot{
			UID: uid("budget", a.trace.UID, key), Currency: "USD", LimitMicroUSD: copyAmount(limitMicroUSD),
			KnownSpendMicroUSD: copyAmount(knownSpendMicroUSD), CoverageStatus: coverage, RecordedAt: time.Now().UTC(),
		}}
		a.budgets[key] = record
	}
	a.submitBudgetLocked(record)
}

// RetryBudget submits the snapshot of key again if the recorder refused it. It
// never takes a new snapshot.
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

// submitBudgetLocked holds a.mu across Submit, which never blocks, so that
// concurrent callers cannot queue the same snapshot twice.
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

// Finish ends the root span and finalizes the trace once.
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
	a.submit(observability.Batch{TraceOutcome: &observability.TraceOutcome{
		UID: uid("outcome", a.trace.UID), Status: status, EndedAt: time.Now().UTC(),
	}})
}

// uid derives a stable UUID-shaped identifier (name-based, version 5 layout).
func uid(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	b := sum[:16]
	b[6] = b[6]&0x0f | 0x50
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// clean makes free text storable: single line, bounded.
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

// enumish upper-cases an identifier into the enum key form the store requires.
func enumish(value string) string {
	var out strings.Builder
	for _, r := range strings.ToUpper(value) {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' {
			out.WriteRune(r)
		} else {
			out.WriteByte('_')
		}
	}
	text := out.String()
	if text == "" || text[0] < 'A' || text[0] > 'Z' {
		text = "X_" + text
	}
	if len(text) > 80 {
		text = text[:80]
	}
	return text
}

// Fingerprint returns a stable digest of the parts for configuration identity.
func Fingerprint(parts ...string) []byte {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return sum[:]
}

func nowUTC() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

// once reports whether this is the first submission of the record UID.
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
