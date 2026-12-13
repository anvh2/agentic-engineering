package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestExecutionEventsReplayIdempotentlyAndRefuseAChangedReplay(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	live := startTurn(t, db)
	at := time.Now().UTC()
	event := models.ExecutionEvent{TurnID: live.Turn, Sequence: 1, Kind: "tool", OccurredAt: at,
		Payload: []models.ExecutionObservation{{Kind: models.ObservationKindCommand, Command: "go test", Paths: []string{"a.go"}}}}
	if err := db.WriteExecutionEvents(ctx, []models.ExecutionEvent{event}); err != nil {
		t.Fatal(err)
	}
	if err := db.WriteExecutionEvents(ctx, []models.ExecutionEvent{event}); err != nil {
		t.Fatalf("an identical replay = %v", err)
	}
	changed := event
	changed.Payload = []models.ExecutionObservation{{Kind: models.ObservationKindCommand, Command: "rm -rf"}}
	if err := db.WriteExecutionEvents(ctx, []models.ExecutionEvent{changed}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a changed payload = %v", err)
	}
	kind := event
	kind.Kind = "other"
	if err := db.WriteExecutionEvents(ctx, []models.ExecutionEvent{kind}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a changed kind = %v", err)
	}
	ghost := models.ExecutionEvent{TurnID: 999, Sequence: 1, Kind: "tool", OccurredAt: at}
	if err := db.WriteExecutionEvents(ctx, []models.ExecutionEvent{ghost}); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("an unknown turn = %v", err)
	}
	var rows int
	if err := db.db.QueryRowContext(ctx, `SELECT count(*) FROM execution_events`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("event rows = %d, %v", rows, err)
	}
}

func TestRecentExecutionEventsReturnTheNewestInOrder(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	live := startTurn(t, db)
	var events []models.ExecutionEvent
	for sequence := 1; sequence <= 5; sequence++ {
		events = append(events, models.ExecutionEvent{TurnID: live.Turn, Sequence: sequence, Kind: "text", OccurredAt: time.Now().UTC(),
			Payload: []models.ExecutionObservation{{Kind: models.ObservationKindText, Output: "line"}}})
	}
	if err := db.WriteExecutionEvents(ctx, events); err != nil {
		t.Fatal(err)
	}
	recent, err := db.RecentExecutionEvents(ctx, live.Execution, 3)
	if err != nil || len(recent) != 3 || recent[0].Sequence != 3 || recent[2].Sequence != 5 {
		t.Fatalf("recent = %+v, %v", recent, err)
	}
	if empty, err := db.RecentExecutionEvents(ctx, 999, 3); err != nil || len(empty) != 0 {
		t.Fatalf("another execution = %+v, %v", empty, err)
	}
}
