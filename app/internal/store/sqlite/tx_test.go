package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestCoordinationRollsBackPanickingCallback(t *testing.T) {
	ctx := context.Background()
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "tx.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close coordination store: %v", err)
		}
	})
	seedExecution(t, db.db, seededParticipant.ExecutionUID)
	boom := errors.New("transaction test panic")
	func() {
		defer func() {
			if recovered := recover(); recovered != boom {
				t.Errorf("got panic %v, want %v", recovered, boom)
			}
		}()
		err := db.Transaction(ctx, func(tx store.Tx) error {
			if err := tx.InsertParticipant(ctx, seededParticipant, time.Now()); err != nil {
				return err
			}
			panic(boom)
		})
		t.Fatalf("callback returned instead of panicking: %v", err)
	}()
	if _, err := db.GetParticipantRecord(ctx, seededParticipant.ID); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("rolled-back participant found or store unusable: %v", err)
	}
}

// seededParticipant is a participant of the execution seedExecution stores.
var seededParticipant = runtimemodel.ParticipantRecord{
	ID:           "par_seeded",
	ObjectiveID:  "obj_seeded",
	ExecutionUID: "execution-seeded",
	Username:     "dev",
	Agent:        "CODEX",
	Role:         "Developer",
	Workdir:      "/work",
}

// seedExecution stores an issue with an execution and its conversation, the
// owner of a generation.
func seedExecution(t *testing.T, db *sql.DB, uid string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, statement := range []string{
		`INSERT INTO issues(uid, issue_key, title, created_at, updated_at, record) VALUES ('issue-` + uid + `', '` + uid + `', 'seed', '` + now + `', '` + now + `', '{}')`,
		`INSERT INTO executions(uid, issue_id, phase, version, checkpoint, created_at, updated_at)
			SELECT '` + uid + `', id, 'PREPARING', 1, '{}', '` + now + `', '` + now + `' FROM issues WHERE uid = 'issue-` + uid + `'`,
		`INSERT INTO conversations(ref_source, ref_id, created_at, updated_at)
			SELECT 'ISSUE', uid, '` + now + `', '` + now + `' FROM issues WHERE uid = 'issue-` + uid + `'`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("seed execution: %v", err)
		}
	}
}
