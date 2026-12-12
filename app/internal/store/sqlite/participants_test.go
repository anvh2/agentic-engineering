package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

// The desktop lists a generation's participants by username with their
// configuration decoded.
func TestListParticipantRecordsDecodesTheConfiguration(t *testing.T) {
	ctx := context.Background()
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "participants.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	seedRunningTurn(t, db.db)
	exec(t, db.db, `UPDATE execution_participants SET languages = '["go"]', assigned = '["a.md"]'`)
	records, err := db.ListParticipantRecords(ctx, "o")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Username != "fixture" || records[0].Duty != runtimemodel.DutyAssignee ||
		len(records[0].Languages) != 1 || len(records[0].Assigned) != 1 {
		t.Fatalf("participants = %+v", records)
	}
	none, err := db.ListParticipantRecords(ctx, "another")
	if err != nil || none == nil || len(none) != 0 {
		t.Fatalf("another generation = %+v, %v", none, err)
	}
}
