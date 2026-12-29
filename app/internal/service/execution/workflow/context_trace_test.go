package workflow

import (
	"testing"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

func TestRepositoryStepsShowOnlyWhatWasMeasured(t *testing.T) {
	at := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	steps := repositorySteps([]agent.ToolRecord{
		{
			ID:             "mapped",
			Repository:     "map",
			RequestOrdinal: 1,
			Completed:      true,
			ResultBytes:    900,
			Latency:        40 * time.Millisecond,
			CalledAt:       at,
		},
		{
			ID:          "untimed",
			Repository:  "nav.references",
			Completed:   true,
			ResultBytes: 10,
			CalledAt:    at,
		},
		{
			ID:             "refused",
			Repository:     "nav.symbols",
			RequestOrdinal: 2,
			Completed:      true,
			IsError:        true,
			CalledAt:       at,
		},
		{
			ID:             "cut",
			Repository:     "map",
			RequestOrdinal: 3,
			CalledAt:       at,
		},
	})
	for i, want := range []struct {
		action, operation, bytes, latency, outcome string
		status                                     observability.SpanStatus
		components                                 int
	}{
		{"map", "map", "900", "40", "", observability.SpanStatusSucceeded, 1},
		{"nav", "nav.references", "10", "", "", observability.SpanStatusSucceeded, 1},
		{"nav", "nav.symbols", "0", "0", "failed", observability.SpanStatusFailed, 0},
		{"map", "map", "", "", "no_result", observability.SpanStatusUnavailable, 0},
	} {
		got := steps[i]
		if got.action != want.action || got.status != want.status || got.attributes["operation"] != want.operation ||
			got.attributes["result_bytes"] != want.bytes || got.attributes["latency_ms"] != want.latency ||
			got.attributes["outcome"] != want.outcome || len(got.components) != want.components {
			t.Errorf("step %d = %+v", i, got)
		}
	}
	component := steps[0].components[0]
	if component.ComponentKey != "repo:map" || component.Kind != contextKindRepository || component.Action != observability.ContextActionRetrieved || *component.ContentBytes != 900 {
		t.Fatalf("component = %+v", component)
	}
}
