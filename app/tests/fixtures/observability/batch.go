package observability

import (
	"time"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	models "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

func Batch() observabilityapi.Batch {
	return observabilityapi.Batch{
		Trace: models.Trace{
			UID:          "e9eb6e93-bdfc-4359-b022-7400939734c5",
			TraceID:      "0123456789abcdef0123456789abcdef",
			ProjectUID:   "project-1",
			IssueUID:     "issue-1",
			ExecutionUID: "execution-1",
			Attempt:      1,
			Name:         "Synthetic test",
			Status:       "RUNNING",
			StartedAt:    time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
		},
		Spans: []models.Span{{
			UID:        "span-1",
			Name:       "model.invoke",
			Kind:       "MODEL",
			Status:     "SUCCEEDED",
			Source:     "NATIVE_HARNESS",
			StartedAt:  time.Date(2026, 12, 2, 10, 0, 1, 0, time.UTC),
			Attributes: map[string]string{"model": "test"},
		}},
	}
}

func EvidenceBatch() observabilityapi.Batch {
	b := Batch()
	at := b.Trace.StartedAt
	b.Agents = []models.TraceAgent{{
		UID:        "agent-snapshot-1",
		AgentUID:   "agent-1",
		Role:       "DEVELOPER",
		Harness:    "CLAUDE",
		CapturedAt: at,
	}}
	b.Turns = []models.AgentTurn{{
		UID:           "turn-1",
		TraceAgentUID: "agent-snapshot-1",
		SpanUID:       "span-1",
		Ordinal:       1,
		Phase:         "IMPLEMENTING",
		Status:        models.TurnStatusSucceeded,
		StartedAt:     at,
	}}
	b.Context = []models.ContextComponent{{
		UID:          "context-1",
		SpanUID:      "span-1",
		ComponentKey: "engineering",
		Kind:         "KNOWLEDGE",
		Action:       "RETRIEVED",
		LoadPolicy:   "ON_DEMAND",
		Source:       "AE_RUNTIME",
		OccurredAt:   at,
	}}
	b.Knowledge = []models.KnowledgeAccess{{
		UID:                 "access-1",
		AgentTurnUID:        "turn-1",
		ContextComponentUID: "context-1",
		OccurredAt:          at,
	}}
	b.Acceptance = []models.AcceptanceEvidence{{
		UID:          "acceptance-1",
		CriterionKey: "AC-01",
		Verdict:      models.AcceptanceVerdictPassed,
		ObservedAt:   at,
	}}
	b.Delivery = []models.DeliveryArtifact{{
		UID:         "delivery-1",
		SpanUID:     "span-1",
		Kind:        models.ArtifactKindCommit,
		ArtifactRef: "synthetic-commit",
		ObservedAt:  at,
	}}
	return b
}
