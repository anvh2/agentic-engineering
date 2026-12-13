//go:build stress

package stress_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestStoreSurvivesConcurrentReadersAndWriters(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: criteria})
	ctx := context.Background()
	const writers, perWriter, readers = 8, 40, 8
	var wait sync.WaitGroup
	errs := make(chan error, writers*perWriter+readers*perWriter)
	for w := range writers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for n := range perWriter {
				key := fmt.Sprintf("w%d-%d", w, n)
				if _, err := f.DB.AddIssueComment(ctx, f.IssueID, models.IssueComment{Key: &key, Actor: models.ActorHuman, Content: key}); err != nil {
					errs <- fmt.Errorf("write %s: %w", key, err)
				}
			}
		}()
	}
	for range readers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for range perWriter {
				if _, err := f.DB.Issue(ctx, f.IssueID); err != nil {
					errs <- fmt.Errorf("read issue: %w", err)
				}
				if _, err := f.DB.Executions(ctx); err != nil {
					errs <- fmt.Errorf("read executions: %w", err)
				}
			}
		}()
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	var stored int
	if err := f.SQL(t).QueryRow(`SELECT COUNT(*) FROM issue_comments WHERE issue_id = ?`, f.IssueID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != writers*perWriter {
		t.Fatalf("stored %d comments, want %d", stored, writers*perWriter)
	}
	f.CheckInvariants(t)
}
