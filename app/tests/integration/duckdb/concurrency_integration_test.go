//go:build duckdbintegration

package duckdb_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
	fixtures "github.com/anvh2/agentic-engineering/app/tests/fixtures/observability"
)

func TestConcurrentIngestion(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	db, err := duckdb.Open(ctx, filepath.Join(t.TempDir(), "concurrent.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := duckdb.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	store, err := duckdb.New(db)
	if err != nil {
		t.Fatal(err)
	}

	const writers = 8
	start := make(chan struct{})
	results := make(chan error, writers)
	for i := 0; i < writers; i++ {
		go func() {
			<-start
			results <- store.Ingest(ctx, fixtures.EvidenceBatch())
		}()
	}
	close(start)
	for i := 0; i < writers; i++ {
		if err := <-results; err != nil {
			t.Errorf("concurrent replay: %v", err)
		}
	}
	if t.Failed() {
		return
	}
	fixtures.AssertEvidenceCounts(t, db)

	start = make(chan struct{})
	for i := 0; i < writers; i++ {
		go func(index int) {
			batch := fixtures.EvidenceBatch()
			if index%2 == 0 {
				batch.Acceptance[0].UID = "rollback-candidate"
				batch.Delivery[0].ArtifactRef = "conflicting-commit"
			}
			<-start
			results <- store.Ingest(ctx, batch)
		}(i)
	}
	close(start)
	var succeeded, conflicted int
	for i := 0; i < writers; i++ {
		err := <-results
		if err == nil {
			succeeded++
		} else if errors.Is(err, observabilityapi.ErrConflictingReplay) {
			conflicted++
		} else {
			t.Errorf("unexpected ingestion error: %v", err)
		}
	}
	if succeeded != writers/2 || conflicted != writers/2 {
		t.Fatalf("got %d successes and %d conflicts", succeeded, conflicted)
	}
	fixtures.AssertEvidenceCounts(t, db)
}
