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
