package tracing

import (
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

	mu       sync.Mutex
	counters map[string]int
	agents   map[string]string // agent UID -> snapshot UID
	turns    map[string]int    // snapshot UID -> last ordinal
	ordinals map[string]int    // turn key -> assigned ordinal, so a replay keeps it
	root     *Span
	finished bool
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
			StartedAt:    info.StartedAt.UTC(),
		},
		counters: map[string]int{}, agents: map[string]string{}, turns: map[string]int{}, ordinals: map[string]int{},
	}
	a.root = a.Start(nil, "EXECUTION", "execution", observability.SourceAeRuntime, "root", nil)
	return a
}

// TraceUID returns the public trace ID ("" when disabled).
func (a *Attempt) TraceUID() string {
	if a == nil {
		return ""
	}
	return a.trace.UID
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
	span := &Span{attempt: a, uid: uid("span", a.trace.UID, key), started: time.Now().UTC(), kind: kind}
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
		UID: uid("turn", a.trace.UID, turnKey), TraceAgentUID: agentSnapshot, SpanUID: span.uid,
		Ordinal: ordinal, Phase: enumish(phase), Status: status, StartedAt: startedAt.UTC(), EndedAt: &ended,
	}
	a.submit(observability.Batch{Turns: []observability.AgentTurn{turn}})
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
	a.submit(observability.Batch{Context: []observability.ContextComponent{c}})
	return c.UID
}

// KnowledgeAccess links a turn to observed context evidence.
func (a *Attempt) KnowledgeAccess(turnUID, componentUID string) {
	if a == nil || turnUID == "" || componentUID == "" {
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
	a.submit(observability.Batch{Usage: []observability.Usage{u}})
}

// Acceptance records an observed criterion verdict (not approval state).
func (a *Attempt) Acceptance(span *Span, criterion string, verdict observability.AcceptanceVerdict, ref string) {
	if a == nil {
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
	a.submit(observability.Batch{Delivery: []observability.DeliveryArtifact{{
		UID: uid("delivery", a.trace.UID, string(kind), ref), SpanUID: span.UID(),
		Kind: kind, ArtifactRef: clean(ref, "artifact"), ObservedAt: time.Now().UTC(),
	}}})
}

// Configuration records a sanitized configuration fingerprint.
func (a *Attempt) Configuration(fingerprint string, metadata map[string]string) {
	if a == nil || fingerprint == "" {
		return
	}
	a.submit(observability.Batch{Configurations: []observability.ConfigurationSnapshot{{
		UID: uid("config", a.trace.UID, fingerprint), Fingerprint: fingerprint, Metadata: metadata, CapturedAt: time.Now().UTC(),
	}}})
}

// Budget records the historical budget view; it never enforces anything.
func (a *Attempt) Budget(key string, limitMicroUSD, knownSpendMicroUSD *int64, coverage observability.CoverageStatus) {
	if a == nil {
		return
	}
	a.submit(observability.Batch{Budgets: []observability.BudgetSnapshot{{
		UID: uid("budget", a.trace.UID, key), Currency: "USD", LimitMicroUSD: limitMicroUSD,
		KnownSpendMicroUSD: knownSpendMicroUSD, CoverageStatus: coverage, RecordedAt: time.Now().UTC(),
	}}})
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
