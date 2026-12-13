package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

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
		record := models.Role{Name: "inside", Instructions: "x", Status: models.RoleStatusActive, CreatedAt: time.Now(), UpdatedAt: time.Now()}
		if err := record.Create(bind(tx).WithContext(ctx)); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("transaction error = %v", err)
	}
	count, err := models.NewRoleQuerySet(ctx, onDatabase).NameEq("inside").Count()
	if err != nil || count != 0 {
		t.Fatalf("records after rollback = %d, %v", count, err)
	}
}
