package memory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestTransaction(t *testing.T) {
	ctx := context.Background()
	s := New()
	p := coordination.Project{ID: "p", Name: "project"}
	o := coordination.Objective{ID: "o", ProjectID: p.ID, WakeBudget: 2}
	abort := errors.New("abort")
	write := func(tx store.Coordination) error {
		if err := tx.InsertProject(ctx, p, time.Now()); err != nil {
			return err
		}
		return tx.InsertObjective(ctx, o, time.Now())
	}
	err := s.Transaction(ctx, func(tx store.Coordination) error {
		if err := write(tx); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatalf("expected rollback: %v", err)
	}
	if err := s.RequireProject(ctx, p.ID); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("project escaped rollback: %v", err)
	}
	if err := s.Transaction(ctx, write); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FindObjective(ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	err = s.Transaction(ctx, func(tx store.Coordination) error {
		if err := tx.CountWake(ctx, o.ID); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.CountWake(ctx, o.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CountWake(ctx, o.ID); !errors.Is(err, store.ErrStale) {
		t.Fatalf("expected exhausted wake budget: %v", err)
	}
}

func TestSettleObjectiveClosesSessionsOnceAndRefusesARunningTurn(t *testing.T) {
	ctx := context.Background()
	s := New()
	p := coordination.Project{ID: "p", Name: "project"}
	o := coordination.Objective{ID: "o", ProjectID: p.ID, WakeBudget: 2}
	if err := s.InsertProject(ctx, p, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertObjective(ctx, o, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.SettleObjective(ctx, "missing", "DONE", time.Now()); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("unknown objective: %v", err)
	}
	s.mu.Lock()
	s.participants["par"] = participantRecord{profile: coordination.ParticipantRecord{ID: "par", ObjectiveID: o.ID}}
	s.sessions["ses"] = sessionRecord{session: coordination.TurnSession{ID: "ses", ParticipantID: "par"}, state: "ACTIVE"}
	s.turns["trn"] = turnRecord{start: coordination.TurnStart{SessionID: "ses"}, state: "RUNNING"}
	s.mu.Unlock()
	if err := s.SettleObjective(ctx, o.ID, "DONE", time.Now()); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a running turn: %v", err)
	}
	s.mu.Lock()
	s.turns["trn"] = turnRecord{start: coordination.TurnStart{SessionID: "ses"}, state: "SUCCEEDED"}
	s.mu.Unlock()
	for range 2 { // settling again is harmless
		if err := s.SettleObjective(ctx, o.ID, "DONE", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	view, _ := s.FindObjective(ctx, o.ID)
	if view.Status != "DONE" || s.sessions["ses"].state != "CLOSED" {
		t.Fatalf("status %s, session %s", view.Status, s.sessions["ses"].state)
	}
}
