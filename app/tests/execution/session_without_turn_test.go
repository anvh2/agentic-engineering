package execution_test

import (
	"testing"

	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// G3 / P-30: BeginTurn writes RetireIdleSession, CreateSession (with a fresh
// Claude session UUID) and StartTurn as separate statements
// (internal/service/execution/runtime/turns.go). When StartTurn fails, an
// ACTIVE session with no turn remains. The next turn must not pass
// --resume for a session the native CLI never created.
func TestSessionCreatedWithoutATurnIsNotResumed(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	db := f.SQL(t)
	// Test-only fault: refuse every new turn row until the trigger is dropped.
	if _, err := db.Exec(`CREATE TRIGGER qa_refuse_turn BEFORE INSERT ON execution_turns
		BEGIN SELECT RAISE(ABORT, 'qa: injected StartTurn failure'); END`); err != nil {
		t.Fatal(err)
	}
	f.Start(t)
	first := f.WaitIdle(t)
	t.Logf("first start ended in %s (%q)", first.Phase, first.Metadata.Error)
	if _, err := db.Exec(`DROP TRIGGER qa_refuse_turn`); err != nil {
		t.Fatal(err)
	}
	var orphans int
	if err := db.QueryRow(`SELECT COUNT(*) FROM execution_sessions s WHERE s.status = 'ACTIVE'
		AND NOT EXISTS (SELECT 1 FROM execution_turns t WHERE t.session_id = s.id)`).Scan(&orphans); err != nil {
		t.Fatal(err)
	}
	if orphans != 0 {
		t.Errorf("%d ACTIVE session(s) with no turn remain after the failed start", orphans)
	}
	if specs := f.AssigneeAdapter().Specs(); len(specs) != 0 {
		t.Fatalf("no native turn may run while StartTurn fails: %+v", specs)
	}

	runToReview(t, f)
	retry := f.AssigneeAdapter().Specs()[0]
	if retry.NativeSessionID != "" || retry.NewSessionID == "" {
		t.Fatalf("retry resumes a session the native CLI never created: NativeSessionID=%q NewSessionID=%q",
			retry.NativeSessionID, retry.NewSessionID)
	}
	f.CheckInvariants(t)
}
