//go:build duckdbintegration

package execution_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// A revision selects quality knowledge that was absent from the initial
// implementation. The agent log and persisted trace must describe that turn,
// rather than replay the context snapshot captured before the first turn.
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
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	var assigneeRuns []workflowapi.Run
	for _, run := range view.Runs {
		if run.Duty == runtimemodel.DutyAssignee {
			assigneeRuns = append(assigneeRuns, run)
		}
	}
	if len(assigneeRuns) != 2 || assigneeRuns[0].Context.AvailableDocuments != 1 || assigneeRuns[1].Context.AvailableDocuments != 2 {
		t.Fatalf("phase-specific agent log selection: %+v", assigneeRuns)
	}
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	traces, err := store.ListTraces(t.Context(), f.IssueID, 10)
	if err != nil || len(traces) != 1 {
		t.Fatalf("traces: %v %d", err, len(traces))
	}
	detail, err := store.GetTrace(t.Context(), traces[0].Trace.ExecutionUID, view.Attempt)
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
	var first, second string
	assigneeTraceAgent := ""
	for _, traceAgent := range detail.Agents {
		if traceAgent.AgentUID == f.Assignee.ID {
			assigneeTraceAgent = traceAgent.UID
		}
	}
	for _, turn := range detail.Turns {
		if turn.TraceAgentUID == assigneeTraceAgent {
			if first == "" {
				first = turn.SpanUID
			} else {
				second = turn.SpanUID
			}
		}
	}
	if first == "" || second == "" {
		t.Fatalf("assignee trace turns missing: %+v", detail.Turns)
	}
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
