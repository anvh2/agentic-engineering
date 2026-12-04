package memory

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestExecutionLifecycle(t *testing.T) {
	ctx := context.Background()
	s := NewExecutions()
	if err := s.SaveWorkingProjects(ctx, []working.Project{{ID: "p"}}, false); err != nil {
		t.Fatal(err)
	}
	issue := working.Issue{
		ID: "i", Project: "p", IssueKey: "AE", Status: working.Todo,
		Priority: working.High, WorkspacePolicy: working.Isolated, CommitPolicy: working.NoCommits,
	}
	if err := s.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	cp := store.ExecutionCheckpoint{
		UID: "e", IssueUID: "i", Phase: "IMPLEMENTING", Attempt: 1, Data: []byte("{}"),
	}
	if err := s.SaveExecution(ctx, cp); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveExecution(ctx, cp); !errors.Is(err, store.ErrStale) {
		t.Fatalf("expected stale checkpoint, got %v", err)
	}
	if err := s.LinkExecutionRun(ctx, "e", 1, "turn", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	event := store.ExecutionEvent{TurnID: "turn", Sequence: 1, Kind: "message", Payload: "[]"}
	if err := s.WriteExecutionEvents(ctx, []store.ExecutionEvent{event, event}); err != nil {
		t.Fatal(err)
	}
	next := event
	next.Sequence = 2
	conflict := event
	conflict.Payload = "{}"
	if err := s.WriteExecutionEvents(ctx, []store.ExecutionEvent{next, conflict}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("expected event conflict, got %v", err)
	}
	events, err := s.RecentExecutionEvents(ctx, "e", 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("expected atomic event rollback: %+v, %v", events, err)
	}
	for _, phase := range []string{"IN_REVIEW", "ACCEPTING", "ACCEPTED"} {
		cp.Version++
		cp.Phase = phase
		if err := s.SaveExecution(ctx, cp); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := s.WorkingIssue(ctx, "i")
	if err != nil || saved.Status != working.Done || saved.Revision != 4 {
		t.Fatalf("unexpected final issue: %+v, %v", saved, err)
	}
	checkpoints, err := s.LoadExecutions(ctx)
	if err != nil || len(checkpoints) != 1 || checkpoints[0].Version != 4 {
		t.Fatalf("unexpected checkpoints: %+v, %v", checkpoints, err)
	}
	checkpoints[0].Data[0] = 'x'
	checkpoints, err = s.LoadExecutions(ctx)
	if err != nil || string(checkpoints[0].Data) != "{}" {
		t.Fatalf("checkpoint mutation leaked: %+v, %v", checkpoints, err)
	}
}
