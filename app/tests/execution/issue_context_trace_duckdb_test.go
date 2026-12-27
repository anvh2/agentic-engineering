//go:build duckdbintegration

package execution_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// The Tracer shows the reads of a turn as steps of it: neither a turn nor a
// model call, and with what Antra measured only.
func TestContextReadsAreStepsOfTheirTurnDuckDB(t *testing.T) {
	store, closeStore := openTraceStore(t, filepath.Join(t.TempDir(), "context.duckdb"))
	defer closeStore()
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(context.Background()) }()
	f := execfixture.New(t, execfixture.Options{MCP: true, Tracer: recorder})
	limits := approvedDocument(t, f, f.Project, "Limits", limitsText, true)
	listContext(t, f, documentEntry(limits, "The limits", true))
	f.AssigneeAdapter().Queue(reading(f.Implement(change), limits, limits))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), nil))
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
	named := map[string][]observability.Span{}
	for _, span := range detail.Spans {
		named[span.Name] = append(named[span.Name], span)
	}
	if len(named["agent.turn"]) != 2 || len(named["model.usage"]) != 0 || len(named["context.discovery"]) != 1 || len(named["context.read"]) != 2 {
		t.Fatalf("steps: %d turns, %d model calls, %d discoveries, %d reads", len(named["agent.turn"]), len(named["model.usage"]), len(named["context.discovery"]), len(named["context.read"]))
	}
	stage := named["context.discovery"][0]
	if stage.EndedAt == nil || stage.DurationMS == nil || stage.Status != observability.SpanStatusSucceeded || stage.Attributes["tool_calls"] != "2" {
		t.Fatalf("discovery = %+v", stage)
	}
	repeated := 0
	for _, step := range named["context.read"] {
		if step.ParentUID != stage.UID {
			t.Errorf("a read is under %q", step.ParentUID)
		}
		if step.Attributes["outcome"] == "repeated" {
			repeated++
		}
	}
	actions := map[observability.ContextAction]int{}
	for _, component := range detail.Context {
		if component.ComponentKey == limits+"@r1" && component.Kind == "MEMORY" {
			actions[component.Action]++
			if component.Action == observability.ContextActionAvailable && component.ContentBytes != nil {
				t.Errorf("a listed text has a size: %d", *component.ContentBytes)
			}
		}
	}
	// Listed for each duty, loaded twice and supplied once.
	if repeated != 1 || actions[observability.ContextActionAvailable] != 2 || actions[observability.ContextActionRetrieved] != 2 || actions[observability.ContextActionInjected] != 1 {
		t.Fatalf("%d repeated, actions %v", repeated, actions)
	}
}
