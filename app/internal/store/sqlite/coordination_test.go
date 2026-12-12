package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestCoordinationRollsBackPanickingCallback(t *testing.T) {
	ctx := context.Background()
	db, err := OpenCoordination(ctx, filepath.Join(t.TempDir(), "tx.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close coordination store: %v", err)
		}
	})
	boom := errors.New("transaction test panic")
	func() {
		defer func() {
			if recovered := recover(); recovered != boom {
				t.Errorf("got panic %v, want %v", recovered, boom)
			}
		}()
		err := db.Transaction(ctx, func(tx store.Coordination) error {
			project := coordination.Project{ID: "project", Name: "fixture"}
			if err := tx.InsertProject(ctx, project, time.Now()); err != nil {
				return err
			}
			panic(boom)
		})
		t.Fatalf("callback returned instead of panicking: %v", err)
	}()
	if err := db.RequireProject(ctx, "project"); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("rolled-back project found or store unusable: %v", err)
	}
}
