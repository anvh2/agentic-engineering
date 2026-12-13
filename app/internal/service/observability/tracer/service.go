package tracer

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/budget"
	tracerapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/tracer/api"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

const maxAttempts = 50

type IssueSource interface {
	IssueState(issueID string) observabilityapi.IssueState
}

type HealthSource func(traceUID string) (health tracerapi.Persistence, known bool)

type Service struct {
	reader Reader
	issues IssueSource
	health HealthSource
	status func() tracerapi.Observability
}

func (s *Service) WithHealth(health HealthSource, pipeline func() tracerapi.Observability) *Service {
	s.health, s.status = health, pipeline
	return s
}

func New(reader Reader, source IssueSource) *Service {
	return &Service{reader: reader, issues: source}
}

func (s *Service) GetExecutionTrace(ctx context.Context, issueID string, attempt int) (tracerapi.View, error) {
	view := tracerapi.View{
		SchemaVersion: tracerapi.SchemaVersion,
		Attempts:      []tracerapi.AttemptSummary{},
		Issue:         tracerapi.IssueInfo{ID: issueID},
	}
	if s.status != nil {
		pipeline := s.status()
		view.Pipeline = &pipeline
	}
	var live observabilityapi.IssueState
	if s.issues != nil {
		live = s.issues.IssueState(issueID)
		view.Issue = issueInfo(issueID, live)
	}
	if s.reader == nil {
		view.Reason = tracerapi.ReasonUnavailable
		return view, nil
	}
	summaries, err := s.reader.ListTraces(ctx, issueID, maxAttempts)
	if err != nil {
		return view, err
	}
	if len(summaries) == 0 {
		view.Reason = tracerapi.ReasonNoTelemetry
		return view, nil
	}
	sort.Slice(summaries, func(i, j int) bool { return summaries[i].Trace.Attempt < summaries[j].Trace.Attempt })
	for _, summary := range summaries {
		view.Attempts = append(view.Attempts, summarize(summary, live))
	}
	if attempt == 0 {
		attempt = summaries[len(summaries)-1].Trace.Attempt
	}
	var chosen *observabilityapi.TraceSummary
	for i := range summaries {
		if summaries[i].Trace.Attempt == attempt {
			chosen = &summaries[i]
		}
	}
	if chosen == nil {
		view.Reason = tracerapi.ReasonNoAttempt
		return view, nil
	}
	detail, err := s.reader.GetTrace(ctx, chosen.Trace.ExecutionUID, attempt)
	if errors.Is(err, observabilityapi.ErrTraceNotFound) {
		view.Reason = tracerapi.ReasonNoAttempt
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

func issueInfo(id string, e observabilityapi.IssueState) tracerapi.IssueInfo {
	return tracerapi.IssueInfo{
		ID:              id,
		Key:             e.Key,
		Title:           e.Title,
		Phase:           e.Phase,
		Active:          e.Active,
		CurrentAttempt:  e.Attempt,
		Assignee:        e.Assignee,
		Reviewer:        e.Reviewer,
		RepositoryCount: e.Repositories,
	}
}

func status(t observabilityapi.TraceSummary, live observabilityapi.IssueState) string {
	if t.Finalized {
		return string(t.Trace.Status)
	}
	if live.Attempt == t.Trace.Attempt {
		switch {
		case live.Active:
			return "RUNNING"
		case live.AwaitingReview:
			return "AWAITING_REVIEW"
		}
	}
	return "OPEN"
}

func spanStatus(stored observability.SpanStatus, attempt tracerapi.AttemptSummary) string {
	if stored == observability.SpanStatusRunning && !attempt.Finalized && attempt.Status != "RUNNING" {
		return attempt.Status
	}
	return string(stored)
}

func summarize(t observabilityapi.TraceSummary, live observabilityapi.IssueState) tracerapi.AttemptSummary {
	summary := tracerapi.AttemptSummary{
		Attempt:   t.Trace.Attempt,
		Status:    status(t, live),
		Finalized: t.Finalized,
		StartedAt: t.Trace.StartedAt.UTC().Format(time.RFC3339Nano),
		SpanCount: t.SpanCount,
		Totals:    totals(t.Usage),
	}
	if t.Trace.EndedAt != nil {
		summary.EndedAt = t.Trace.EndedAt.UTC().Format(time.RFC3339Nano)
		ms := t.Trace.EndedAt.Sub(t.Trace.StartedAt).Milliseconds()
		summary.DurationMS = &ms
	}
	return summary
}

func totals(u observabilityapi.UsageTotals) tracerapi.Totals {
	coverage := "UNAVAILABLE"
	switch {
	case u.Records > 0 && u.CostedRecords == u.Records:
		coverage = "COMPLETE"
	case u.CostedRecords > 0:
		coverage = "PARTIAL"
	}
	return tracerapi.Totals{
		Records:             u.Records,
		CostedRecords:       u.CostedRecords,
		UncachedInputTokens: u.UncachedInputTokens,
		CacheReadTokens:     u.CacheReadTokens,
		CacheCreationTokens: u.CacheCreationTokens,
		OutputTokens:        u.OutputTokens,
		ReasoningTokens:     u.ReasoningTokens,
		CostMicroUSD:        u.CostMicroUSD,
		CostCoverage:        coverage,
		Simulated:           u.Simulated,
	}
}

func project(d observabilityapi.TraceDetail, live observabilityapi.IssueState) *tracerapi.Attempt {
	origin := d.Summary.Trace.StartedAt
	rel := func(at time.Time) int64 { return max(0, at.Sub(origin).Milliseconds()) }
	out := &tracerapi.Attempt{
		AttemptSummary: summarize(d.Summary, live),
		TraceID:        d.Summary.Trace.TraceID,
		Spans:          []tracerapi.Span{},
		Events:         []tracerapi.Event{},
		Usage:          []tracerapi.Usage{},
		Context:        []tracerapi.ContextItem{},
		Agents:         []tracerapi.Agent{},
		Turns:          []tracerapi.Turn{},
		Knowledge:      []tracerapi.Access{},
		Acceptance:     []tracerapi.Acceptance{},
		Delivery:       []tracerapi.Delivery{},
		Configurations: []tracerapi.Configuration{},
		Truncated:      append([]string{}, d.Truncated...),
	}
	for _, s := range d.Spans {
		span := tracerapi.Span{
			ID:         s.UID,
			ParentID:   s.ParentUID,
			Name:       s.Name,
			Kind:       s.Kind,
			Status:     spanStatus(s.Status, out.AttemptSummary),
			Source:     string(s.Source),
			StartMS:    rel(s.StartedAt),
			DurationMS: s.DurationMS,
			Attributes: nonNil(s.Attributes),
		}
		out.Spans = append(out.Spans, span)
	}
	for _, e := range d.Events {
		event := tracerapi.Event{
			ID:         e.UID,
			SpanID:     e.SpanUID,
			Name:       e.Name,
			AtMS:       rel(e.OccurredAt),
			Source:     string(e.Source),
			Attributes: nonNil(e.Attributes),
		}
		out.Events = append(out.Events, event)
	}
	for _, u := range d.Usage {
		usage := tracerapi.Usage{
			SpanID:              u.SpanUID,
			Provider:            u.Provider,
			Model:               u.Model,
			UncachedInputTokens: u.UncachedInputTokens,
			CacheReadTokens:     u.CacheReadTokens,
			CacheCreationTokens: u.CacheCreationTokens,
			OutputTokens:        u.OutputTokens,
			ReasoningTokens:     u.ReasoningTokens,
			CostMicroUSD:        u.CostMicroUSD,
			CostKind:            string(u.CostKind),
			Simulated:           u.Provider == observability.ProviderAgentMock,
		}
		out.Usage = append(out.Usage, usage)
	}
	for _, c := range d.Context {
		item := tracerapi.ContextItem{
			ID:              c.UID,
			SpanID:          c.SpanUID,
			Key:             c.ComponentKey,
			Kind:            c.Kind,
			Action:          string(c.Action),
			LoadPolicy:      c.LoadPolicy,
			Bytes:           c.ContentBytes,
			EstimatedTokens: c.EstimatedTokens,
			Reason:          c.SelectionReason,
			Source:          string(c.Source),
		}
		out.Context = append(out.Context, item)
	}
	for _, a := range d.Agents {
		out.Agents = append(out.Agents, tracerapi.Agent{ID: a.UID, AgentID: a.AgentUID, Role: a.Role, Harness: a.Harness})
	}
	for _, t := range d.Turns {
		turn := tracerapi.Turn{
			ID:      t.UID,
			AgentID: t.TraceAgentUID,
			SpanID:  t.SpanUID,
			Ordinal: t.Ordinal,
			Phase:   t.Phase,
			Status:  string(t.Status),
			StartMS: rel(t.StartedAt),
		}
		if t.EndedAt != nil {
			ms := t.EndedAt.Sub(t.StartedAt).Milliseconds()
			turn.DurationMS = &ms
		}
		out.Turns = append(out.Turns, turn)
	}
	for _, k := range d.Knowledge {
		out.Knowledge = append(out.Knowledge, tracerapi.Access{TurnID: k.AgentTurnUID, ContextID: k.ContextComponentUID})
	}
	for _, a := range d.Acceptance {
		out.Acceptance = append(out.Acceptance, tracerapi.Acceptance{
			ID:        a.UID,
			SpanID:    a.SpanUID,
			Criterion: a.CriterionKey,
			Verdict:   string(a.Verdict),
		})
	}
	for _, a := range d.Delivery {
		out.Delivery = append(out.Delivery, tracerapi.Delivery{ID: a.UID, SpanID: a.SpanUID, Kind: string(a.Kind), Ref: a.ArtifactRef})
	}
	for _, c := range d.Configurations {
		out.Configurations = append(out.Configurations, tracerapi.Configuration{ID: c.UID, Fingerprint: c.Fingerprint, Metadata: nonNil(c.Metadata)})
	}
	out.TokenCoverage = tokenCoverage(out.Spans, out.Turns, out.Usage)
	if n := len(d.Budgets); n > 0 {
		b := d.Budgets[n-1]
		out.Budget = &tracerapi.Budget{
			Currency:      b.Currency,
			LimitMicroUSD: b.LimitMicroUSD,
			Coverage:      string(b.CoverageStatus),
			Enforcement:   budgetEnforcement(d.Events),
		}
	}
	return out
}

const usageGranularityPartial = "partial_turn"

func tokenCoverage(spans []tracerapi.Span, turns []tracerapi.Turn, usage []tracerapi.Usage) tracerapi.TokenCoverage {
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
	out := tracerapi.TokenCoverage{
		Covered: covered,
		Turns:   len(turns),
		Status:  tracerapi.CompletenessUnavailable,
	}
	switch {
	case out.Covered > 0 && out.Covered == out.Turns:
		out.Status = tracerapi.CompletenessComplete
	case len(reported) > 0:
		out.Status = tracerapi.CompletenessPartial
	}
	return out
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

const lossEvent = "telemetry.loss"

func (s *Service) completeness(d observabilityapi.TraceDetail) tracerapi.Completeness {
	var reasons []string
	var dropped, failed, abandoned int64
	for _, e := range d.Events {
		if e.Name != lossEvent {
			continue
		}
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
		return tracerapi.Completeness{Status: tracerapi.CompletenessComplete, Reasons: []string{}}
	}
	return tracerapi.Completeness{Status: tracerapi.CompletenessPartial, Reasons: reasons}
}

func count(v string) int64 {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (s *Service) ListAttemptSummaries(ctx context.Context, issueID string) ([]tracerapi.AttemptSummary, error) {
	out := []tracerapi.AttemptSummary{}
	if s.reader == nil {
		return nil, errors.New("observability storage unavailable")
	}
	var live observabilityapi.IssueState
	if s.issues != nil {
		live = s.issues.IssueState(issueID)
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
