package tracer

import (
	"context"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models/observability"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
)

type fakeReader struct {
	summaries []observability.TraceSummary
	details   map[int]observability.TraceDetail
}

func (f fakeReader) ListTraces(context.Context, string, int) ([]observability.TraceSummary, error) {
	return f.summaries, nil
}

func (f fakeReader) GetTrace(_ context.Context, _ string, attempt int) (observability.TraceDetail, error) {
	if d, ok := f.details[attempt]; ok {
		return d, nil
	}
	return observability.TraceDetail{}, observability.ErrTraceNotFound
}

type fakeIssues struct{ view issues.Execution }

func (f fakeIssues) Get(context.Context, string) (issues.Execution, error) { return f.view, nil }

var origin = time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC)

func summary(attempt int, finalized bool, usage observability.UsageTotals) observability.TraceSummary {
	status := observability.TraceStatusRunning
	if finalized {
		status = observability.TraceStatusSucceeded // the reader merges the outcome into Trace.Status
	}
	return observability.TraceSummary{
		Trace:     observability.Trace{ExecutionUID: "e", Attempt: attempt, TraceID: "t", StartedAt: origin, Status: status},
		Finalized: finalized, SpanCount: 2, Usage: usage,
	}
}

func TestMissingStorageAndMissingTelemetryAreHonest(t *testing.T) {
	view, err := New(nil, nil).GetExecutionTrace(t.Context(), "i", 0)
	if err != nil || view.Available || view.Reason != ReasonUnavailable || view.Attempt != nil {
		t.Fatalf("no storage: %v %+v", err, view)
	}
	view, err = New(fakeReader{}, nil).GetExecutionTrace(t.Context(), "i", 0)
	if err != nil || view.Available || view.Reason != ReasonNoTelemetry || len(view.Attempts) != 0 {
		t.Fatalf("no telemetry: %v %+v", err, view)
	}
}

func TestAttemptSelectionAndNullableTotals(t *testing.T) {
	out := int64(7)
	reader := fakeReader{
		summaries: []observability.TraceSummary{
			summary(2, false, observability.UsageTotals{}),
			summary(1, true, observability.UsageTotals{Records: 1, OutputTokens: &out, Simulated: true}),
		},
		details: map[int]observability.TraceDetail{
			1: {Summary: summary(1, true, observability.UsageTotals{Records: 1, OutputTokens: &out, Simulated: true}),
				Spans: []observability.Span{{UID: "s", Name: "x", Kind: "RUN", Status: "SUCCEEDED", StartedAt: origin.Add(1500 * time.Millisecond)}},
				Usage: []observability.Usage{{SpanUID: "s", Provider: observability.ProviderAgentMock, OutputTokens: &out, CostKind: observability.CostKindUnavailable}}},
			2: {Summary: summary(2, false, observability.UsageTotals{})},
		},
	}
	service := New(reader, fakeIssues{view: issues.Execution{Attempt: 2, Phase: issues.PhaseInReview, IssueKey: "AEP-9"}})
	view, err := service.GetExecutionTrace(t.Context(), "i", 0)
	if err != nil || view.Attempt == nil || view.Attempt.Attempt != 2 || len(view.Attempts) != 2 || view.Attempts[0].Attempt != 1 {
		t.Fatalf("latest attempt must be selected and attempts ordered: %v %+v", err, view)
	}
	if view.Attempt.Status != "AWAITING_REVIEW" || view.Issue.Key != "AEP-9" {
		t.Fatalf("live phase must refine an unfinalized attempt: %+v", view.Attempt.AttemptSummary)
	}
	if tt := view.Attempt.Totals; tt.OutputTokens != nil || tt.CostCoverage != "UNAVAILABLE" || tt.Simulated {
		t.Fatalf("no usage must stay null, not zero: %+v", tt)
	}
	first, err := service.GetExecutionTrace(t.Context(), "i", 1)
	if err != nil || first.Attempt.Status != "SUCCEEDED" || !first.Attempt.Totals.Simulated || first.Attempt.Totals.CostMicroUSD != nil {
		t.Fatalf("attempt 1: %v %+v", err, first.Attempt)
	}
	if sp := first.Attempt.Spans[0]; sp.StartMS != 1500 || sp.DurationMS != nil {
		t.Fatalf("timing must be relative to the trace and unknown durations null: %+v", sp)
	}
	if u := first.Attempt.Usage[0]; !u.Simulated || u.CostMicroUSD != nil || u.CacheReadTokens != nil {
		t.Fatalf("usage: %+v", u)
	}
	missing, err := service.GetExecutionTrace(t.Context(), "i", 9)
	if err != nil || missing.Available || missing.Reason != ReasonNoAttempt || len(missing.Attempts) != 2 {
		t.Fatalf("missing attempt: %v %+v", err, missing)
	}
}

func TestCostCoverageClassification(t *testing.T) {
	cost := int64(5)
	cases := []struct {
		usage observability.UsageTotals
		want  string
	}{
		{observability.UsageTotals{Records: 2, CostedRecords: 2, CostMicroUSD: &cost}, "COMPLETE"},
		{observability.UsageTotals{Records: 2, CostedRecords: 1, CostMicroUSD: &cost}, "PARTIAL"},
		{observability.UsageTotals{Records: 2}, "UNAVAILABLE"},
		{observability.UsageTotals{}, "UNAVAILABLE"},
	}
	for _, c := range cases {
		if got := totals(c.usage).CostCoverage; got != c.want {
			t.Errorf("%+v = %s, want %s", c.usage, got, c.want)
		}
	}
}
