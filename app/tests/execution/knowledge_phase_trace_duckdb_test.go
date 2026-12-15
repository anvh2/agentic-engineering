//go:build duckdbintegration

package execution_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestRevisionKnowledgeSelectionUsesCurrentTurnInLogAndTraceDuckDB(t *testing.T) {
	store, closeStore := openTraceStore(t, filepath.Join(t.TempDir(), "knowledge.duckdb"))
	defer closeStore()
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(context.Background()) }()
	options := knowledgeSessionOptions()
	options.Tracer = recorder
	f := execfixture.New(t, options)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	traces, err := store.ListTraces(t.Context(), f.IssueID, 10)
	if err != nil || len(traces) != 1 {
		t.Fatalf("traces: %v %d", err, len(traces))
	}
	detail, err := store.GetTrace(t.Context(), traces[0].Trace.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	parents := map[string]string{}
	for _, span := range detail.Spans {
		parents[span.UID] = span.ParentUID
	}
	underTurn := func(spanID, turnID string) bool {
		for spanID != "" {
			if spanID == turnID {
				return true
			}
			spanID = parents[spanID]
		}
		return false
	}
	var assigneeTurns []observability.Span
	for _, span := range detail.Spans {
		if span.Name == "agent.turn" && span.Attributes["duty"] == string(models.DutyAssignee) {
			assigneeTurns = append(assigneeTurns, span)
		}
	}
	slices.SortFunc(assigneeTurns, func(a, b observability.Span) int { return a.StartedAt.Compare(b.StartedAt) })
	if len(assigneeTurns) != 2 || assigneeTurns[0].Attributes["available_documents"] != "1" || assigneeTurns[1].Attributes["available_documents"] != "2" {
		t.Fatalf("phase-specific knowledge selection on the assignee turns: %+v", assigneeTurns)
	}
	first, second := assigneeTurns[0].UID, assigneeTurns[1].UID
	var availableInFirst, availableInSecond, skippedInSecond bool
	for _, component := range detail.Context {
		if component.ComponentKey != "revision-rules" {
			continue
		}
		if component.Action == observability.ContextActionAvailable {
			availableInFirst = availableInFirst || underTurn(component.SpanUID, first)
			availableInSecond = availableInSecond || underTurn(component.SpanUID, second)
		}
		if component.Action == observability.ContextActionSkipped {
			skippedInSecond = skippedInSecond || underTurn(component.SpanUID, second)
		}
	}
	if availableInFirst || !availableInSecond || !skippedInSecond {
		t.Fatalf("revision knowledge trace: first=%v second=%v skipped=%v", availableInFirst, availableInSecond, skippedInSecond)
	}
}
