package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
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
		record := team.RoleRecord{Name: "inside", Instructions: "x"}
		if err := record.Create(bind(tx).WithContext(ctx).Select("name", "instructions")); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("transaction error = %v", err)
	}
	count, err := team.NewRoleRecordQuerySet(ctx, onDatabase).NameEq("inside").Count()
	if err != nil || count != 0 {
		t.Fatalf("records after rollback = %d, %v", count, err)
	}
}
