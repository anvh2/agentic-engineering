//go:build duckdbintegration

package execution_test

import (
	"context"
	"path/filepath"
	"testing"

	observabilityapi "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/google/uuid"
)

func TestDirectorMessageAfterReviewKeepsTelemetryCompleteDuckDB(t *testing.T) {
	store, closeStore := openTraceStore(t, filepath.Join(t.TempDir(), "message.duckdb"))
	defer closeStore()
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(context.Background()) }()
	options := execfixture.Options{Description: testCriteria}
	options.Tracer = recorder
	f := execfixture.New(t, options)
	reviewed := runToReview(t, f)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatalf("before any message: %v (%s)", err, recorder.Stats().LastError)
	}
	messages := []struct {
		agentID int64
		queue   func()
	}{
		{
			agentID: reviewed.Reviewer.ID,
			queue: func() {
				f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
			},
		},
		{
			agentID: reviewed.Assignee.ID,
			queue:   func() { f.AssigneeAdapter().Queue(f.Reply("Only the greeting changed.")) },
		},
	}
	for _, message := range messages {
		message.queue()
		if _, err := f.Service.SendConversationMessage(t.Context(), f.IssueID, uuid.NewString(), "please confirm", 1, []int64{message.agentID}); err != nil {
			t.Fatal(err)
		}
		f.Wait(t, models.ExecutionPhaseInReview)
		if err := recorder.Flush(t.Context()); err != nil {
			t.Errorf("after a message to %d: %v (%s)", message.agentID, err, recorder.Stats().LastError)
		}
	}
	detail, err := store.GetTrace(t.Context(), attemptOf(t, store, f.IssueID))
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range detail.Events {
		if event.Name == "telemetry.loss" {
			t.Errorf("the trace recorded a loss: %+v", event.Attributes)
		}
	}
}

func attemptOf(t *testing.T, store interface {
	ListTraces(context.Context, int64, int) ([]observabilityapi.TraceSummary, error)
}, issueID int64) int64 {
	t.Helper()
	traces, err := store.ListTraces(t.Context(), issueID, 10)
	if err != nil || len(traces) != 1 {
		t.Fatalf("list traces: %v %d", err, len(traces))
	}
	return traces[0].Trace.AttemptID
}
