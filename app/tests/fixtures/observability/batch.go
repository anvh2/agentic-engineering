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

// EvidenceBatch fills every evidence table the telemetry store keeps for a trace
// with exactly one row: a span, an event, model usage, a context component, a
// configuration snapshot and a budget snapshot.
func EvidenceBatch() api.Batch {
	b := ContextBatch()
	at := b.Trace.StartedAt
	tokens := int64(10)
	cost := int64(25)
	limit := int64(5_000_000)
	b.Events = []api.Event{{
		UID:        "event-1",
		SpanUID:    "span-1",
		Name:       "tool.call",
		OccurredAt: at.Add(2 * time.Second),
		Source:     api.SourceNativeHarness,
		Attributes: map[string]string{"tool": "read"},
	}}
	b.Usage = []api.SpanUsage{{
		UID:                 "usage-1",
		SpanUID:             "span-1",
		Harness:             "CLAUDE",
		ProviderRequestID:   "request-1",
		Model:               "test",
		ObservedAt:          at.Add(3 * time.Second),
		UncachedInputTokens: &tokens,
		OutputTokens:        &tokens,
		CostMicroUSD:        &cost,
		CostKind:            api.CostKindReported,
	}}
	b.Configurations = []api.ConfigurationSnapshot{{
		UID:         "configuration-1",
		Fingerprint: "configuration-fingerprint",
		Metadata:    map[string]string{"model": "test"},
		CapturedAt:  at,
	}}
	b.Budgets = []api.BudgetSnapshot{{
		UID:            "budget-1",
		Currency:       "USD",
		LimitMicroUSD:  &limit,
		CoverageStatus: api.CoverageStatusComplete,
		RecordedAt:     at,
	}}
	return b
}
