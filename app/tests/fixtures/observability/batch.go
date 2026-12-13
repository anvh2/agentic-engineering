package observability

import (
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/observability"
)

func Batch() api.Batch {
	return api.Batch{
		Trace: api.Trace{
			UID:           "e9eb6e93-bdfc-4359-b022-7400939734c5",
			TraceID:       "0123456789abcdef0123456789abcdef",
			ProjectID:     1,
			IssueID:       1,
			AttemptID:     1,
			AttemptNumber: 1,
			Name:          "Synthetic test",
			Status:        "RUNNING",
			StartedAt:     time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
		},
		Spans: []api.Span{{
			UID:        "span-1",
			Name:       "model.invoke",
			Kind:       "MODEL",
			Status:     "RUNNING",
			Source:     "NATIVE_HARNESS",
			StartedAt:  time.Date(2026, 12, 2, 10, 0, 1, 0, time.UTC),
			Attributes: map[string]string{"model": "test"},
		}},
	}
}

func ContextBatch() api.Batch {
	b := Batch()
	b.Context = []api.ContextComponent{{
		UID:          "context-1",
		SpanUID:      "span-1",
		ComponentKey: "engineering",
		Kind:         "KNOWLEDGE",
		Action:       api.ContextActionRead,
		LoadPolicy:   "ON_DEMAND",
		Source:       "AE_RUNTIME",
		OccurredAt:   b.Trace.StartedAt,
	}}
	return b
}
