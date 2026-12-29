//go:build duckdbintegration

package execution_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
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

// Commands of antra repo and reads of Project Memory share one discovery
// step. The trace names the operation, never the command.
func TestRepositoryCommandsJoinTheDiscoveryStepDuckDB(t *testing.T) {
	store, closeStore := openTraceStore(t, filepath.Join(t.TempDir(), "repository.duckdb"))
	defer closeStore()
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(context.Background()) }()
	f := execfixture.New(t, execfixture.Options{
		MCP:             true,
		AssigneeHarness: models.HarnessClaude,
		ReviewerHarness: models.HarnessClaude,
		Tracer:          recorder,
	})
	limits := approvedDocument(t, f, f.Project, "Limits", limitsText, true)
	listContext(t, f, documentEntry(limits, "The limits", true))
	implement := reading(f.Implement(change), limits)
	implement.Observe = func(context.Context, agent.TurnSpec) ([]agent.Event, error) {
		call := `{"message":{"id":"m1","model":"claude-haiku-4-5-20251001","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"antra repo map --dir /private/place"}}]}}`
		result := `{"message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"two worktrees"}]}}`
		return []agent.Event{
			{Seq: 1, Type: "assistant", Raw: json.RawMessage(call)},
			{Seq: 2, Type: "user", Raw: json.RawMessage(result)},
		}, nil
	}
	f.AssigneeAdapter().Queue(implement)
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), nil))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatalf("telemetry persistence: %v (%s)", err, recorder.Stats().LastError)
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
	if len(named["context.discovery"]) != 1 || len(named["context.map"]) != 1 || len(named["context.read"]) != 1 {
		t.Fatalf("steps: %d discoveries, %d maps, %d reads", len(named["context.discovery"]), len(named["context.map"]), len(named["context.read"]))
	}
	stage, mapped := named["context.discovery"][0], named["context.map"][0]
	if stage.Attributes["tool_calls"] != "2" || mapped.ParentUID != stage.UID || named["context.read"][0].ParentUID != stage.UID || mapped.StartedAt.Before(stage.StartedAt) {
		t.Fatalf("discovery = %+v, map = %+v", stage, mapped)
	}
	found := false
	for _, component := range detail.Context {
		if component.Kind == "REPOSITORY" && component.SpanUID == mapped.UID {
			found = component.ComponentKey == "repo:map" && component.ContentBytes != nil && *component.ContentBytes > 0
		}
	}
	if !found {
		t.Fatal("the map has no recorded size")
	}
	recorded, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(recorded), "/private/place") {
		t.Fatal("the trace holds an argument of the command")
	}
}
