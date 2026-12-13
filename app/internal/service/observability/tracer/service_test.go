package tracer

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"
	tracerapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/tracer/api"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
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

type fakeIssues struct{ state observabilityapi.IssueState }

func (f fakeIssues) IssueState(string) observabilityapi.IssueState { return f.state }

var origin = time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC)

func summary(attempt int, finalized bool, usage observability.UsageTotals) observability.TraceSummary {
	status := observability.TraceStatusRunning
	if finalized {
		status = observability.TraceStatusSucceeded // the reader merges the outcome into Trace.Status
	}
	return observability.TraceSummary{
		Trace: observability.Trace{
			ExecutionUID: "e",
			Attempt:      attempt,
			TraceID:      "t",
			StartedAt:    origin,
			Status:       status,
		},
		Finalized: finalized,
		SpanCount: 2,
		Usage:     usage,
	}
}

func TestMissingStorageAndMissingTelemetryAreHonest(t *testing.T) {
	view, err := New(nil, nil).GetExecutionTrace(t.Context(), "i", 0)
	if err != nil || view.Available || view.Reason != tracerapi.ReasonUnavailable || view.Attempt != nil {
		t.Fatalf("no storage: %v %+v", err, view)
	}
	view, err = New(fakeReader{}, nil).GetExecutionTrace(t.Context(), "i", 0)
	if err != nil || view.Available || view.Reason != tracerapi.ReasonNoTelemetry || len(view.Attempts) != 0 {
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
			1: {
				Summary: summary(1, true, observability.UsageTotals{Records: 1, OutputTokens: &out, Simulated: true}),
				Spans: []observability.Span{{
					UID:       "s",
					Name:      "x",
					Kind:      "RUN",
					Status:    "SUCCEEDED",
					StartedAt: origin.Add(1500 * time.Millisecond),
				}},
				Usage: []observability.SpanUsage{{
					SpanUID:      "s",
					Provider:     observability.ProviderAgentMock,
					OutputTokens: &out,
					CostKind:     observability.CostKindUnavailable,
				}},
			},
			2: {Summary: summary(2, false, observability.UsageTotals{})},
		},
	}
	service := New(reader, fakeIssues{state: observabilityapi.IssueState{Attempt: 2, AwaitingReview: true, Key: "AEP-9"}})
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
	if err != nil || missing.Available || missing.Reason != tracerapi.ReasonNoAttempt || len(missing.Attempts) != 2 {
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

func detail(events ...observability.Event) observability.TraceDetail {
	return observability.TraceDetail{Summary: summary(1, true, observability.UsageTotals{}), Events: events}
}

func TestCompletenessIsPartialWhenFragmentsWereLostOrAreStillPending(t *testing.T) {
	complete := New(fakeReader{}, nil).completeness(detail())
	if complete.Status != tracerapi.CompletenessComplete || len(complete.Reasons) != 0 {
		t.Fatalf("a trace with no loss evidence is complete: %+v", complete)
	}
	marker := observability.Event{
		Name:       lossEvent,
		Attributes: map[string]string{"dropped": "1", "failed": "2", "abandoned": "0"},
	}
	later := observability.Event{
		Name:       lossEvent,
		Attributes: map[string]string{"dropped": "1", "failed": "3", "abandoned": "0"},
	}
	got := New(fakeReader{}, nil).completeness(detail(marker, later))
	if got.Status != tracerapi.CompletenessPartial || len(got.Reasons) != 1 || !strings.Contains(got.Reasons[0], "1 dropped, 3 failed") {
		t.Fatalf("the persisted marker must make the trace partial with the latest counts: %+v", got)
	}
	live := New(fakeReader{}, nil).WithHealth(func(string) (tracerapi.Persistence, bool) { return tracerapi.Persistence{Pending: 4}, true }, nil)
	if got := live.completeness(detail()); got.Status != tracerapi.CompletenessPartial || !strings.Contains(got.Reasons[0], "4 telemetry fragments") {
		t.Fatalf("pending persistence is not completeness: %+v", got)
	}
	unknown := New(fakeReader{}, nil).WithHealth(func(string) (tracerapi.Persistence, bool) { return tracerapi.Persistence{}, false }, nil)
	if got := unknown.completeness(detail()); got.Status != tracerapi.CompletenessPartial {
		t.Fatalf("an unvouched trace must not read as complete: %+v", got)
	}
	truncated := observability.TraceDetail{
		Summary:   summary(1, true, observability.UsageTotals{}),
		Truncated: []string{"spans"},
	}
	if got := New(fakeReader{}, nil).completeness(truncated); got.Status != tracerapi.CompletenessPartial {
		t.Fatalf("a truncated read is partial: %+v", got)
	}
}

func TestPipelineStateIsSurfacedWithoutATrace(t *testing.T) {
	service := New(nil, nil).WithHealth(nil, func() tracerapi.Observability {
		return tracerapi.Observability{State: "DEGRADED", Reasons: []string{"OTLP receiver unavailable"}}
	})
	view, err := service.GetExecutionTrace(t.Context(), "i", 0)
	if err != nil || view.Pipeline == nil || view.Pipeline.State != "DEGRADED" || view.Reason != tracerapi.ReasonUnavailable {
		t.Fatalf("degraded observability must be visible even with no trace: %v %+v", err, view)
	}
}

func TestBudgetEnforcementFollowsTheRecordedPolicyNotAGuess(t *testing.T) {
	event := func(name, mode string) observability.Event {
		return observability.Event{Name: name, Attributes: map[string]string{"enforcement": mode}}
	}
	cases := map[string]struct {
		events []observability.Event
		want   string
	}{
		"a trace from before enforcement existed could only warn": {nil, "WARN_ONLY"},
		"warn policy":                   {[]observability.Event{event("budget.policy", "WARN")}, "WARN_ONLY"},
		"hard policy":                   {[]observability.Event{event("budget.policy", "HARD")}, "HARD_STOP"},
		"the newest recorded mode wins": {[]observability.Event{event("budget.policy", "WARN"), event("budget.decision", "HARD")}, "HARD_STOP"},
		"unrelated events are ignored":  {[]observability.Event{event("api_request", "HARD")}, "WARN_ONLY"},
	}
	for name, tc := range cases {
		if got := budgetEnforcement(tc.events); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

// AEP-08 Attempt 2: four Codex turns reported usage, three persistent Claude
// turns did not, and the headline total read as complete. Coverage counts
// turns with usage, including usage recorded on a span below the turn, and a
// turn with several records counts once.
func TestTokenCoverageCountsTurnsWithUsage(t *testing.T) {
	var spans []tracerapi.Span
	var turns []tracerapi.Turn
	var usage []tracerapi.Usage
	for i := 1; i <= 7; i++ {
		turn := fmt.Sprintf("turn-%d", i)
		spans = append(spans, tracerapi.Span{ID: turn, ParentID: "root"}, tracerapi.Span{ID: turn + "-native", ParentID: turn})
		turns = append(turns, tracerapi.Turn{ID: turn, SpanID: turn})
		if i%2 == 0 || i == 7 { // the reviewer's turns 2, 4, 6 and 7
			usage = append(usage, tracerapi.Usage{SpanID: turn + "-native"}, tracerapi.Usage{SpanID: turn})
		}
	}
	got := tokenCoverage(append(spans, tracerapi.Span{ID: "root"}), turns, usage)
	if got != (tracerapi.TokenCoverage{Covered: 4, Turns: 7, Status: tracerapi.CompletenessPartial}) {
		t.Fatalf("coverage = %+v", got)
	}
	if got := tokenCoverage(spans, turns, nil); got.Status != tracerapi.CompletenessUnavailable {
		t.Fatalf("no usage is unavailable, not zero: %+v", got)
	}
	all := append(usage, tracerapi.Usage{SpanID: "turn-1"}, tracerapi.Usage{SpanID: "turn-3-native"}, tracerapi.Usage{SpanID: "turn-5"})
	if got := tokenCoverage(spans, turns, all); got.Status != tracerapi.CompletenessComplete || got.Covered != 7 {
		t.Fatalf("all turns reported: %+v", got)
	}
}

// #125: a turn whose usage is partial (an interrupted turn, or a report with
// unattributed usage) is not covered, even beside complete usage of the turn;
// usage that is only partial still makes the coverage PARTIAL, not UNAVAILABLE.
func TestTokenCoverageDoesNotCountPartialUsage(t *testing.T) {
	spans := []tracerapi.Span{
		{ID: "turn-1"}, {ID: "turn-1-model", ParentID: "turn-1"},
		{ID: "turn-2"}, {
			ID:         "turn-2-model",
			ParentID:   "turn-2",
			Attributes: map[string]string{"granularity": "partial_turn"},
		},
		{ID: "turn-2-aux", ParentID: "turn-2", Attributes: map[string]string{"granularity": "turn_total"}},
	}
	turns := []tracerapi.Turn{{ID: "turn-1", SpanID: "turn-1"}, {ID: "turn-2", SpanID: "turn-2"}}
	usage := []tracerapi.Usage{{SpanID: "turn-1-model"}, {SpanID: "turn-2-model"}, {SpanID: "turn-2-aux"}}
	if got := tokenCoverage(spans, turns, usage); got != (tracerapi.TokenCoverage{Covered: 1, Turns: 2, Status: tracerapi.CompletenessPartial}) {
		t.Fatalf("coverage = %+v", got)
	}
	if got := tokenCoverage(spans, turns[1:], usage[1:2]); got != (tracerapi.TokenCoverage{Covered: 0, Turns: 1, Status: tracerapi.CompletenessPartial}) {
		t.Fatalf("partial-only usage is PARTIAL, not UNAVAILABLE: %+v", got)
	}
}

func TestOpenSpansDoNotReadAsRunningAfterTheAutonomousWorkEnded(t *testing.T) {
	for _, tc := range []struct {
		name    string
		stored  observability.SpanStatus
		attempt tracerapi.AttemptSummary
		want    string
	}{
		{"live attempt", observability.SpanStatusRunning, tracerapi.AttemptSummary{Status: "RUNNING"}, "RUNNING"},
		{"waiting for the Director", observability.SpanStatusRunning, tracerapi.AttemptSummary{Status: "AWAITING_REVIEW"}, "AWAITING_REVIEW"},
		{"open without a live execution", observability.SpanStatusRunning, tracerapi.AttemptSummary{Status: "OPEN"}, "OPEN"},
		{"finalized attempt keeps the store's reading", observability.SpanStatusRunning, tracerapi.AttemptSummary{Status: "FAILED", Finalized: true}, "RUNNING"},
		{"recorded outcome", observability.SpanStatusSucceeded, tracerapi.AttemptSummary{Status: "AWAITING_REVIEW"}, "SUCCEEDED"},
	} {
		if got := spanStatus(tc.stored, tc.attempt); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}
