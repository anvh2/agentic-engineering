// Package tracer turns the storage-neutral observability read model into the
// view the Execution Tracer screen renders. It never fabricates data: missing
// telemetry is an unavailable view, unknown measurements stay null and local
// orchestration is never given a price.
package tracer

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models/observability"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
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

type Service struct {
	reader observability.Reader
	issues IssueSource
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

type Attempt struct {
	AttemptSummary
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
			ID: s.UID, ParentID: s.ParentUID, Name: s.Name, Kind: s.Kind, Status: string(s.Status), Source: string(s.Source),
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
	if n := len(d.Budgets); n > 0 {
		b := d.Budgets[n-1]
		out.Budget = &Budget{Currency: b.Currency, LimitMicroUSD: b.LimitMicroUSD, Coverage: string(b.CoverageStatus), Enforcement: "WARN_ONLY"}
	}
	return out
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}
