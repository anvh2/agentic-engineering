package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
)

// A query builder bound to a transaction runs inside it, and binding one does
// not move another off its own connection.
func TestBindRunsOnTheGivenConnection(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "orm.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	onDatabase := bind(db)
	rollback := errors.New("roll back")
	err = withTransaction(ctx, db, func(tx *sql.Tx) error {
		record := knowledgemodel.Document{Kind: knowledgemodel.KindDocument, Name: "inside", Content: "x"}
		if err := record.Create(bind(tx).WithContext(ctx)); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("transaction error = %v", err)
	}
	count, err := knowledgemodel.NewDocumentQuerySet(ctx, onDatabase).Count()
	if err != nil || count != 0 {
		t.Fatalf("records after rollback = %d, %v", count, err)
	}
}
