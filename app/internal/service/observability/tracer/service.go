// Package tracer turns the storage-neutral observability read model into the
// view the Execution Tracer screen renders. It never fabricates data: missing
// telemetry is an unavailable view, unknown measurements stay null and local
// orchestration is never given a price.
package tracer

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	issues "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/budget"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

// Reasons an attempt view is empty.
const (
	ReasonUnavailable = "STORAGE_UNAVAILABLE"
	ReasonNoTelemetry = "NO_TELEMETRY"
	ReasonNoAttempt   = "NO_SUCH_ATTEMPT"
)

// SchemaVersion changes whenever the view contract does.
const SchemaVersion = 2

// maxAttempts bounds the attempts listed for one issue.
const maxAttempts = 50

// IssueSource supplies authoritative lifecycle state. issues.Service does.
type IssueSource interface {
	Get(ctx context.Context, issueID string) (issues.Execution, error)
}

// Persistence is what the recorder knows about one trace's writes. Pending
// fragments were accepted but are not yet committed.
type Persistence struct{ Dropped, Failed, Abandoned, Pending uint64 }

// HealthSource reports process-local persistence health. known is false when
// the process cannot vouch for the trace (loss tracking overflowed).
type HealthSource func(traceUID string) (health Persistence, known bool)

// Observability describes the telemetry pipeline itself, not one trace. It is
// how a degraded or absent pipeline becomes visible instead of silent.
type Observability struct {
	// State is ACTIVE, DEGRADED or UNAVAILABLE. DEGRADED means executions run
	// normally but some telemetry is not being collected; Reasons says which.
	State   string   `json:"state"`
	Reasons []string `json:"reasons"`
	// Providers says per harness whether provider telemetry is ENABLED or NOT_CONFIGURED.
	Providers map[string]string `json:"providers"`
	// Provider telemetry (OTLP) counters since this process started.
	Admitted     uint64 `json:"admitted"`
	Rejected     uint64 `json:"rejected"`
	Duplicates   uint64 `json:"duplicates"`
	Uncorrelated uint64 `json:"uncorrelated"`
	// Recorder counters since this process started.
	Persisted uint64 `json:"persisted"`
	Pending   uint64 `json:"pending"`
	Failed    uint64 `json:"failed"`
	Dropped   uint64 `json:"dropped"`
	Abandoned uint64 `json:"abandoned"`
}

type Service struct {
	reader observability.Reader
	issues IssueSource
	health HealthSource
	status func() Observability
}

// WithHealth attaches live persistence health. Without it completeness comes
// from the stored trace alone.
func (s *Service) WithHealth(health HealthSource, pipeline func() Observability) *Service {
	s.health, s.status = health, pipeline
	return s
}

// Telemetry completeness values.
const (
	CompletenessComplete    = "COMPLETE"
	CompletenessPartial     = "PARTIAL"
	CompletenessUnavailable = "UNAVAILABLE"
)

// Completeness says whether the stored trace can be read as the whole story.
// A partial trace always carries the reasons; it is never shown as complete.
type Completeness struct {
	Status  string   `json:"status"`
	Reasons []string `json:"reasons"`
}

// New accepts a nil reader, which yields an honest unavailable view.
func New(reader observability.Reader, source IssueSource) *Service {
	return &Service{reader: reader, issues: source}
}

type View struct {
	SchemaVersion int              `json:"schemaVersion"`
	Available     bool             `json:"available"`
	Reason        string           `json:"reason"`
	Issue         IssueInfo        `json:"issue"`
	Attempts      []AttemptSummary `json:"attempts"`
	Attempt       *Attempt         `json:"attempt"`
	// Pipeline is nil when the process has no telemetry pipeline to describe.
	Pipeline *Observability `json:"pipeline"`
}

type IssueInfo struct {
	ID              string `json:"id"`
	Key             string `json:"key"`
	Title           string `json:"title"`
	Phase           string `json:"phase"`
	Active          bool   `json:"active"`
	CurrentAttempt  int    `json:"currentAttempt"`
	Assignee        string `json:"assignee"`
	Reviewer        string `json:"reviewer"`
	RepositoryCount int    `json:"repositoryCount"`
}

type AttemptSummary struct {
	Attempt    int    `json:"attempt"`
	Status     string `json:"status"`
	Finalized  bool   `json:"finalized"`
	StartedAt  string `json:"startedAt"`
	EndedAt    string `json:"endedAt"`
	DurationMS *int64 `json:"durationMs"`
	SpanCount  int64  `json:"spanCount"`
	Totals     Totals `json:"totals"`
}

type Totals struct {
	Records             int64  `json:"records"`
	CostedRecords       int64  `json:"costedRecords"`
	UncachedInputTokens *int64 `json:"uncachedInputTokens"`
	CacheReadTokens     *int64 `json:"cacheReadTokens"`
	CacheCreationTokens *int64 `json:"cacheCreationTokens"`
	OutputTokens        *int64 `json:"outputTokens"`
	ReasoningTokens     *int64 `json:"reasoningTokens"`
	// CostMicroUSD is the sum of priced records only; see CostCoverage.
	CostMicroUSD *int64 `json:"costMicroUsd"`
	CostCoverage string `json:"costCoverage"` // COMPLETE, PARTIAL or UNAVAILABLE
	Simulated    bool   `json:"simulated"`    // AgentMock usage, never provider billing
}

// TokenCoverage says how many agent turns of an attempt have provider usage.
// Totals over a PARTIAL set are a lower bound, never the attempt's usage
// (AEP-08 Attempt 2 showed 8,153,346 tokens from the Codex turns alone).
type TokenCoverage struct {
	Covered int    `json:"covered"`
	Turns   int    `json:"turns"`
	Status  string `json:"status"` // COMPLETE, PARTIAL or UNAVAILABLE
}

type Attempt struct {
	AttemptSummary
	TokenCoverage  TokenCoverage   `json:"tokenCoverage"`
	TraceID        string          `json:"traceId"`
	Spans          []Span          `json:"spans"`
	Events         []Event         `json:"events"`
	Usage          []Usage         `json:"usage"`
	Context        []ContextItem   `json:"context"`
	Agents         []Agent         `json:"agents"`
	Turns          []Turn          `json:"turns"`
	Knowledge      []Access        `json:"knowledge"`
	Acceptance     []Acceptance    `json:"acceptance"`
	Delivery       []Delivery      `json:"delivery"`
	Configurations []Configuration `json:"configurations"`
	Budget         *Budget         `json:"budget"`
	Truncated      []string        `json:"truncated"`
	Completeness   Completeness    `json:"completeness"`
}

type Span struct {
	ID         string            `json:"id"`
	ParentID   string            `json:"parentId"`
	Name       string            `json:"name"`
	Kind       string            `json:"kind"`
	Status     string            `json:"status"`
	Source     string            `json:"source"`
	StartMS    int64             `json:"startMs"`
	DurationMS *int64            `json:"durationMs"`
	Attributes map[string]string `json:"attributes"`
}

type Event struct {
	ID         string            `json:"id"`
	SpanID     string            `json:"spanId"`
	Name       string            `json:"name"`
	AtMS       int64             `json:"atMs"`
	Source     string            `json:"source"`
	Attributes map[string]string `json:"attributes"`
}

type Usage struct {
	SpanID              string `json:"spanId"`
	Provider            string `json:"provider"`
	Model               string `json:"model"`
	UncachedInputTokens *int64 `json:"uncachedInputTokens"`
	CacheReadTokens     *int64 `json:"cacheReadTokens"`
	CacheCreationTokens *int64 `json:"cacheCreationTokens"`
	OutputTokens        *int64 `json:"outputTokens"`
	ReasoningTokens     *int64 `json:"reasoningTokens"`
	CostMicroUSD        *int64 `json:"costMicroUsd"`
	CostKind            string `json:"costKind"` // REPORTED, ESTIMATED or UNAVAILABLE
	Simulated           bool   `json:"simulated"`
}

type ContextItem struct {
	ID              string `json:"id"`
	SpanID          string `json:"spanId"`
	Key             string `json:"key"`
	Kind            string `json:"kind"`
	Action          string `json:"action"` // AVAILABLE, SELECTED, INJECTED or RETRIEVED
	LoadPolicy      string `json:"loadPolicy"`
	Bytes           *int64 `json:"bytes"`
	EstimatedTokens *int64 `json:"estimatedTokens"`
	Reason          string `json:"reason"`
	Source          string `json:"source"`
}

type Agent struct {
	ID      string `json:"id"`
	AgentID string `json:"agentId"`
	Role    string `json:"role"`
	Harness string `json:"harness"`
}

type Turn struct {
	ID         string `json:"id"`
	AgentID    string `json:"agentId"`
	SpanID     string `json:"spanId"`
	Ordinal    int    `json:"ordinal"`
	Phase      string `json:"phase"`
	Status     string `json:"status"`
	StartMS    int64  `json:"startMs"`
	DurationMS *int64 `json:"durationMs"`
}

type Access struct {
	TurnID    string `json:"turnId"`
	ContextID string `json:"contextId"`
}

type Acceptance struct {
	ID        string `json:"id"`
	SpanID    string `json:"spanId"`
	Criterion string `json:"criterion"`
	Verdict   string `json:"verdict"`
}

type Delivery struct {
	ID     string `json:"id"`
	SpanID string `json:"spanId"`
	Kind   string `json:"kind"`
	Ref    string `json:"ref"`
}

type Configuration struct {
	ID          string            `json:"id"`
	Fingerprint string            `json:"fingerprint"`
	Metadata    map[string]string `json:"metadata"`
}

// Budget is the historical snapshot. SQLite settings remain the only budget
// authority, and the budget only warns.
type Budget struct {
	Currency      string `json:"currency"`
	LimitMicroUSD *int64 `json:"limitMicroUsd"`
	Coverage      string `json:"coverage"`
	Enforcement   string `json:"enforcement"`
}

// GetExecutionTrace returns the issue's attempts and one attempt in full.
// attempt 0 selects the latest.
func (s *Service) GetExecutionTrace(ctx context.Context, issueID string, attempt int) (View, error) {
	view := View{SchemaVersion: SchemaVersion, Attempts: []AttemptSummary{}, Issue: IssueInfo{ID: issueID}}
	if s.status != nil {
		pipeline := s.status()
		view.Pipeline = &pipeline
	}
	var live issues.Execution
	if s.issues != nil {
		if execution, err := s.issues.Get(ctx, issueID); err == nil {
			live = execution
			view.Issue = issueInfo(issueID, execution)
		}
	}
	if s.reader == nil {
		view.Reason = ReasonUnavailable
		return view, nil
	}
	summaries, err := s.reader.ListTraces(ctx, issueID, maxAttempts)
	if err != nil {
		return view, err
	}
	if len(summaries) == 0 {
		view.Reason = ReasonNoTelemetry
		return view, nil
	}
	sort.Slice(summaries, func(i, j int) bool { return summaries[i].Trace.Attempt < summaries[j].Trace.Attempt })
	for _, summary := range summaries {
		view.Attempts = append(view.Attempts, summarize(summary, live))
	}
	if attempt == 0 {
		attempt = summaries[len(summaries)-1].Trace.Attempt
	}
	var chosen *observability.TraceSummary
	for i := range summaries {
		if summaries[i].Trace.Attempt == attempt {
			chosen = &summaries[i]
		}
	}
	if chosen == nil {
		view.Reason = ReasonNoAttempt
		return view, nil
	}
	detail, err := s.reader.GetTrace(ctx, chosen.Trace.ExecutionUID, attempt)
	if errors.Is(err, observability.ErrTraceNotFound) {
		view.Reason = ReasonNoAttempt
		return view, nil
	}
	if err != nil {
		return view, err
	}
	view.Available = true
	view.Attempt = project(detail, live)
	view.Attempt.Completeness = s.completeness(detail)
	return view, nil
}

func issueInfo(id string, e issues.Execution) IssueInfo {
	return IssueInfo{
		ID: id, Key: e.IssueKey, Title: e.Title, Phase: string(e.Phase), Active: e.Active, CurrentAttempt: e.Attempt,
		Assignee: e.Assignee.Harness, Reviewer: e.Reviewer.Harness, RepositoryCount: len(e.Repositories),
	}
}

// status merges the stored outcome with the authoritative live phase: an
// attempt without an outcome is running, waiting for the Director, or open.
func status(t observability.TraceSummary, live issues.Execution) string {
	if t.Finalized {
		return string(t.Trace.Status)
	}
	if live.Attempt == t.Trace.Attempt {
		switch {
		case live.Active:
			return "RUNNING"
		case live.Phase == issues.PhaseInReview:
			return "AWAITING_REVIEW"
		}
	}
	return "OPEN"
}

// spanStatus is what a span reads as. A span with no stored outcome is running
// only while its attempt is; in an attempt that waits for the Director or is
// open without a live execution it takes the attempt's state, so nothing reads
// as running once the autonomous work has ended. A finalized attempt's open
// spans already read as unavailable from the store.
func spanStatus(stored observability.SpanStatus, attempt AttemptSummary) string {
	if stored == observability.SpanStatusRunning && !attempt.Finalized && attempt.Status != "RUNNING" {
		return attempt.Status
	}
	return string(stored)
}

func summarize(t observability.TraceSummary, live issues.Execution) AttemptSummary {
	summary := AttemptSummary{
		Attempt: t.Trace.Attempt, Status: status(t, live), Finalized: t.Finalized,
		StartedAt: t.Trace.StartedAt.UTC().Format(time.RFC3339Nano), SpanCount: t.SpanCount, Totals: totals(t.Usage),
	}
	if t.Trace.EndedAt != nil {
		summary.EndedAt = t.Trace.EndedAt.UTC().Format(time.RFC3339Nano)
		ms := t.Trace.EndedAt.Sub(t.Trace.StartedAt).Milliseconds()
		summary.DurationMS = &ms
	}
	return summary
}

func totals(u observability.UsageTotals) Totals {
	coverage := "UNAVAILABLE"
	switch {
	case u.Records > 0 && u.CostedRecords == u.Records:
		coverage = "COMPLETE"
	case u.CostedRecords > 0:
		coverage = "PARTIAL"
	}
	return Totals{
		Records: u.Records, CostedRecords: u.CostedRecords, UncachedInputTokens: u.UncachedInputTokens,
		CacheReadTokens: u.CacheReadTokens, CacheCreationTokens: u.CacheCreationTokens, OutputTokens: u.OutputTokens,
		ReasoningTokens: u.ReasoningTokens, CostMicroUSD: u.CostMicroUSD, CostCoverage: coverage, Simulated: u.Simulated,
	}
}

func project(d observability.TraceDetail, live issues.Execution) *Attempt {
	origin := d.Summary.Trace.StartedAt
	rel := func(at time.Time) int64 { return max(0, at.Sub(origin).Milliseconds()) }
	out := &Attempt{
		AttemptSummary: summarize(d.Summary, live), TraceID: d.Summary.Trace.TraceID,
		Spans: []Span{}, Events: []Event{}, Usage: []Usage{}, Context: []ContextItem{}, Agents: []Agent{}, Turns: []Turn{},
		Knowledge: []Access{}, Acceptance: []Acceptance{}, Delivery: []Delivery{}, Configurations: []Configuration{},
		Truncated: append([]string{}, d.Truncated...),
	}
	for _, s := range d.Spans {
		out.Spans = append(out.Spans, Span{
			ID: s.UID, ParentID: s.ParentUID, Name: s.Name, Kind: s.Kind, Status: spanStatus(s.Status, out.AttemptSummary), Source: string(s.Source),
			StartMS: rel(s.StartedAt), DurationMS: s.DurationMS, Attributes: nonNil(s.Attributes),
		})
	}
	for _, e := range d.Events {
		out.Events = append(out.Events, Event{ID: e.UID, SpanID: e.SpanUID, Name: e.Name, AtMS: rel(e.OccurredAt), Source: string(e.Source), Attributes: nonNil(e.Attributes)})
	}
	for _, u := range d.Usage {
		out.Usage = append(out.Usage, Usage{
			SpanID: u.SpanUID, Provider: u.Provider, Model: u.Model, UncachedInputTokens: u.UncachedInputTokens,
			CacheReadTokens: u.CacheReadTokens, CacheCreationTokens: u.CacheCreationTokens, OutputTokens: u.OutputTokens,
			ReasoningTokens: u.ReasoningTokens, CostMicroUSD: u.CostMicroUSD, CostKind: string(u.CostKind),
			Simulated: u.Provider == observability.ProviderAgentMock,
		})
	}
	for _, c := range d.Context {
		out.Context = append(out.Context, ContextItem{
			ID: c.UID, SpanID: c.SpanUID, Key: c.ComponentKey, Kind: c.Kind, Action: string(c.Action), LoadPolicy: c.LoadPolicy,
			Bytes: c.ContentBytes, EstimatedTokens: c.EstimatedTokens, Reason: c.SelectionReason, Source: string(c.Source),
		})
	}
	for _, a := range d.Agents {
		out.Agents = append(out.Agents, Agent{ID: a.UID, AgentID: a.AgentUID, Role: a.Role, Harness: a.Harness})
	}
	for _, t := range d.Turns {
		turn := Turn{ID: t.UID, AgentID: t.TraceAgentUID, SpanID: t.SpanUID, Ordinal: t.Ordinal, Phase: t.Phase, Status: string(t.Status), StartMS: rel(t.StartedAt)}
		if t.EndedAt != nil {
			ms := t.EndedAt.Sub(t.StartedAt).Milliseconds()
			turn.DurationMS = &ms
		}
		out.Turns = append(out.Turns, turn)
	}
	for _, k := range d.Knowledge {
		out.Knowledge = append(out.Knowledge, Access{TurnID: k.AgentTurnUID, ContextID: k.ContextComponentUID})
	}
	for _, a := range d.Acceptance {
		out.Acceptance = append(out.Acceptance, Acceptance{ID: a.UID, SpanID: a.SpanUID, Criterion: a.CriterionKey, Verdict: string(a.Verdict)})
	}
	for _, a := range d.Delivery {
		out.Delivery = append(out.Delivery, Delivery{ID: a.UID, SpanID: a.SpanUID, Kind: string(a.Kind), Ref: a.ArtifactRef})
	}
	for _, c := range d.Configurations {
		out.Configurations = append(out.Configurations, Configuration{ID: c.UID, Fingerprint: c.Fingerprint, Metadata: nonNil(c.Metadata)})
	}
	out.TokenCoverage = tokenCoverage(out.Spans, out.Turns, out.Usage)
	if n := len(d.Budgets); n > 0 {
		b := d.Budgets[n-1]
		out.Budget = &Budget{Currency: b.Currency, LimitMicroUSD: b.LimitMicroUSD, Coverage: string(b.CoverageStatus), Enforcement: budgetEnforcement(d.Events)}
	}
	return out
}

// usageGranularityPartial marks a model.usage span whose usage covers only part
// of its turn (written by issues.trace). Such a turn is not covered.
const usageGranularityPartial = "partial_turn"

// tokenCoverage counts the turns whose span, or a span below it, carries usage
// and none of whose usage is partial.
func tokenCoverage(spans []Span, turns []Turn, usage []Usage) TokenCoverage {
	parent := make(map[string]string, len(spans))
	partial := map[string]bool{}
	for _, s := range spans {
		parent[s.ID] = s.ParentID
		if s.Attributes["granularity"] == usageGranularityPartial {
			partial[s.ID] = true
		}
	}
	turnOf := make(map[string]bool, len(turns))
	for _, t := range turns {
		turnOf[t.SpanID] = true
	}
	reported, incomplete := map[string]bool{}, map[string]bool{}
	for _, u := range usage {
		for id, hops := u.SpanID, 0; id != "" && hops <= len(spans); id, hops = parent[id], hops+1 {
			if turnOf[id] {
				reported[id] = true
				incomplete[id] = incomplete[id] || partial[u.SpanID]
				break
			}
		}
	}
	covered := 0
	for id := range reported {
		if !incomplete[id] {
			covered++
		}
	}
	out := TokenCoverage{Covered: covered, Turns: len(turns), Status: CompletenessUnavailable}
	switch {
	case out.Covered > 0 && out.Covered == out.Turns:
		out.Status = CompletenessComplete
	case len(reported) > 0:
		out.Status = CompletenessPartial
	}
	return out
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// lossEvent mirrors tracing.LossEventName; the read model must not import the writer.
const lossEvent = "telemetry.loss"

// completeness combines three independent witnesses: loss markers persisted in
// the trace, the live recorder's counters, and the stored trace's own shape.
func (s *Service) completeness(d observability.TraceDetail) Completeness {
	var reasons []string
	var dropped, failed, abandoned int64
	for _, e := range d.Events {
		if e.Name != lossEvent {
			continue
		}
		// Each marker holds cumulative counts; the largest is the latest.
		dropped = max(dropped, count(e.Attributes["dropped"]))
		failed = max(failed, count(e.Attributes["failed"]))
		abandoned = max(abandoned, count(e.Attributes["abandoned"]))
	}
	if dropped+failed+abandoned > 0 {
		reasons = append(reasons, fmt.Sprintf("telemetry fragments were lost: %d dropped, %d failed, %d abandoned", dropped, failed, abandoned))
	}
	if s.health != nil {
		h, known := s.health(d.Summary.Trace.UID)
		switch {
		case !known:
			reasons = append(reasons, "telemetry loss tracking overflowed; completeness cannot be vouched for")
		case h.Pending > 0:
			reasons = append(reasons, fmt.Sprintf("%d telemetry fragments are accepted but not yet persisted", h.Pending))
		}
		if h.Dropped+h.Failed+h.Abandoned > 0 && dropped+failed+abandoned == 0 {
			reasons = append(reasons, fmt.Sprintf("telemetry fragments were lost and the loss is not yet persisted: %d dropped, %d failed, %d abandoned", h.Dropped, h.Failed, h.Abandoned))
		}
	}
	if len(d.Truncated) > 0 {
		reasons = append(reasons, "bounded read truncated: "+strings.Join(d.Truncated, ", "))
	}
	if len(reasons) == 0 {
		return Completeness{Status: CompletenessComplete, Reasons: []string{}}
	}
	return Completeness{Status: CompletenessPartial, Reasons: reasons}
}

func count(v string) int64 {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// ListAttemptSummaries reads persisted summaries without loading span detail.
func (s *Service) ListAttemptSummaries(ctx context.Context, issueID string) ([]AttemptSummary, error) {
	out := []AttemptSummary{}
	if s.reader == nil {
		return nil, errors.New("observability storage unavailable")
	}
	var live issues.Execution
	if s.issues != nil {
		live, _ = s.issues.Get(ctx, issueID)
	}
	rows, err := s.reader.ListTraces(ctx, issueID, maxAttempts)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out = append(out, summarize(row, live))
	}
	return out, nil
}

// budgetEnforcement reports the policy the runtime recorded for the attempt.
// Traces from before enforcement existed carry no policy event and could only
// ever warn, so that is the one case where WARN_ONLY is a fact and not a guess.
func budgetEnforcement(events []observability.Event) string {
	mode := ""
	for _, e := range events {
		if e.Name == budget.EventPolicy || e.Name == budget.EventDecision {
			if v := e.Attributes["enforcement"]; v != "" {
				mode = v
			}
		}
	}
	switch mode {
	case "HARD":
		return "HARD_STOP"
	case "WARN":
		return "WARN_ONLY"
	}
	return "WARN_ONLY"
}
