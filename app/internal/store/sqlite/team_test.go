package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func reopenTeam(t *testing.T, path string, db *Store) *Store {
	t.Helper()
	if db != nil {
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	next, err := OpenStore(t.Context(), path, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = next.Close() })
	return next
}

// Effort is stored, survives a restart, can be changed and can be cleared back
// to the native default without touching the rest of the profile.
func TestTeamEffortSurvivesReopenAndUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "team.sqlite")
	db := reopenTeam(t, path, nil)
	profile := team.Profile{
		ID:        "00000000-0000-4000-8000-000000000001",
		Name:      "Developer",
		Username:  "developer",
		Role:      "Developer",
		Harness:   "Claude",
		Model:     "claude-haiku-4-5",
		Effort:    "high",
		Languages: []string{"go"},
	}
	read := func() team.Profile {
		t.Helper()
		got, err := db.TeamAgents(t.Context())
		if err != nil || len(got) != 1 {
			t.Fatalf("team: %+v %v", got, err)
		}
		return got[0]
	}
	if err := db.SaveTeamAgents(t.Context(), []team.Profile{profile}); err != nil {
		t.Fatal(err)
	}
	db = reopenTeam(t, path, db)
	if got := read(); got.Effort != "high" || got.Model != "claude-haiku-4-5" || len(got.Languages) != 1 {
		t.Fatalf("reopened profile: %+v", got)
	}
	profile.Effort = "low"
	if err := db.SaveTeamAgents(t.Context(), []team.Profile{profile}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Effort != "low" {
		t.Fatalf("updated effort: %q", got.Effort)
	}
	profile.Effort = ""
	if err := db.SaveTeamAgents(t.Context(), []team.Profile{profile}); err != nil {
		t.Fatal(err)
	}
	db = reopenTeam(t, path, db)
	if got := read(); got.Effort != "" || got.Model != "claude-haiku-4-5" {
		t.Fatalf("cleared effort: %+v", got)
	}
}

// A configuration written before effort existed, or with a non-text value,
// reads as the native default instead of failing the Team.
func TestTeamEffortToleratesOlderConfigurations(t *testing.T) {
	db := reopenTeam(t, filepath.Join(t.TempDir(), "team.sqlite"), nil)
	profile := team.Profile{
		ID:       "00000000-0000-4000-8000-000000000002",
		Name:     "Reviewer",
		Username: "reviewer",
		Role:     "Reviewer",
		Harness:  "Codex",
	}
	if err := db.SaveTeamAgents(t.Context(), []team.Profile{profile}); err != nil {
		t.Fatal(err)
	}
	for _, configuration := range []string{`{"id":"x"}`, `{"effort":3}`, `[]`} {
		if _, err := db.db.ExecContext(t.Context(), `UPDATE agents SET configuration = ? WHERE uid = ?`, configuration, profile.ID); err != nil {
			t.Fatal(err)
		}
		got, err := db.TeamAgents(t.Context())
		if err != nil || len(got) != 1 || got[0].Effort != "" {
			t.Fatalf("configuration %s: %+v %v", configuration, got, err)
		}
	}
}

func attributionStore(t *testing.T) (*sql.DB, *Store) {
	t.Helper()
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "attribution.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, objective := range []string{"o1", "o2"} {
		seedExecution(t, db, "ex-"+objective)
		exec(t, db, "UPDATE executions SET generation = ? WHERE uid = ?", objective, "ex-"+objective)
	}
	return db, NewStore(db)
}

func saveAgent(t *testing.T, s *Store, uid, username string) {
	t.Helper()
	profile := team.Profile{
		ID:             uid,
		Name:           username,
		Username:       username,
		Role:           "Developer",
		Harness:        team.HarnessClaude,
		Model:          "sonnet",
		Effort:         "high",
		Languages:      []string{"go"},
		Assigned:       []string{},
		AssignedGroups: []string{},
	}
	if err := s.SaveTeamAgents(context.Background(), []team.Profile{profile}); err != nil {
		t.Fatal(err)
	}
}

func insertParticipant(s *Store, id, objective, username, agentID string) error {
	return s.Transaction(context.Background(), func(tx store.Tx) error {
		participant := runtimemodel.ParticipantRecord{
			ID:           id,
			ObjectiveID:  objective,
			ExecutionUID: "ex-" + objective,
			Username:     username,
			Agent:        "CLAUDE",
			AgentID:      agentID,
			Name:         username,
			Role:         "Developer",
			Duty:         runtimemodel.DutyAssignee,
			Model:        "sonnet",
			Workdir:      "/w",
		}
		return tx.InsertParticipant(context.Background(), participant, time.Now())
	})
}

const (
	annUID = "00000000-0000-4000-8000-0000000000a1"
	bobUID = "00000000-0000-4000-8000-0000000000b2"
	cidUID = "00000000-0000-4000-8000-0000000000c3"
)

// Team activity counts every recorded turn of an agent's participants,
// whatever its state and objective, as the snapshots did: one was written
// for each turn of a participant whose agent existed, in the transaction that
// began the turn. A turn of a participant without a Team agent counts for no
// one, and an agent that never ran has no entry.
func TestTeamActivityCountsEveryTurnOfAnAgentsParticipants(t *testing.T) {
	db, s := attributionStore(t)
	saveAgent(t, s, annUID, "ann")
	saveAgent(t, s, bobUID, "bob")
	for _, p := range [][4]string{{"ann1", "o1", "ann", annUID}, {"ann2", "o2", "ann", annUID}, {"solo", "o1", "solo", ""}, {"bob1", "o2", "bob", bobUID}} {
		if err := insertParticipant(s, p[0], p[1], p[2], p[3]); err != nil {
			t.Fatal(err)
		}
	}
	at := "'2026-12-01T00:00:00Z'"
	for _, statement := range []string{
		"INSERT INTO execution_sessions(id,participant_id,workdir,state,created_at) VALUES ('s1','ann1','/w','CLOSED'," + at + "),('s2','ann2','/w','ACTIVE'," + at + "),('s3','solo','/w','CLOSED'," + at + ")",
		"INSERT INTO execution_turns(id,session_id,seq,trigger,prompt,state,started_at,ended_at) VALUES " +
			"('t1','s1',1,'START','a','SUCCEEDED','2026-12-01T00:00:00Z','2026-12-01T00:02:00Z')," +
			"('t2','s1',2,'HUMAN','b','INTERRUPTED','2026-12-01T00:03:00Z','2026-12-01T00:04:00Z')," +
			"('t3','s2',1,'START','c','RUNNING','2026-12-01T00:05:00Z',NULL)," +
			"('t4','s3',1,'START','d','SUCCEEDED','2026-12-01T00:09:00Z','2026-12-01T00:10:00Z')",
	} {
		exec(t, db, statement)
	}
	activity, err := s.TeamAgentActivity(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []team.AgentActivity{{AgentID: annUID, Runs: 3, LastActive: "2026-12-01T00:05:00Z"}}
	if fmt.Sprint(activity) != fmt.Sprint(want) {
		t.Fatalf("activity = %+v, want %+v", activity, want)
	}
}

// An agent that any participant names cannot be deleted, even one that never
// ran; an agent nothing names can. A participant cannot name a missing agent.
func TestAgentDeletionAndParticipantsKeepAttributionWhole(t *testing.T) {
	_, s := attributionStore(t)
	ctx := context.Background()
	saveAgent(t, s, annUID, "ann")
	saveAgent(t, s, bobUID, "bob")
	if err := insertParticipant(s, "ann1", "o1", "ann", annUID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTeamAgent(ctx, annUID); !errors.Is(err, store.ErrAgentReferenced) {
		t.Fatalf("deleting an agent with a participant: %v", err)
	}
	if err := s.DeleteTeamAgent(ctx, bobUID); err != nil {
		t.Fatalf("deleting an unreferenced agent: %v", err)
	}
	if err := insertParticipant(s, "bob1", "o1", "bob", bobUID); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("a participant named a deleted agent: %v", err)
	}
	if err := insertParticipant(s, "solo", "o1", "solo", ""); err != nil {
		t.Fatalf("a participant without a Team agent: %v", err)
	}
}

// Deleting an agent while a participant naming it is written leaves one of two
// outcomes, never a participant without its agent.
func TestConcurrentAgentDeletionNeverOrphansAParticipant(t *testing.T) {
	db, s := attributionStore(t)
	ctx := context.Background()
	kept, deleted := 0, 0
	for i := range 40 {
		uid := fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1)
		saveAgent(t, s, uid, fmt.Sprintf("agent%d", i))
		var insertErr, deleteErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			insertErr = insertParticipant(s, fmt.Sprintf("p%d", i), "o1", fmt.Sprintf("agent%d", i), uid)
		}()
		go func() {
			defer wg.Done()
			deleteErr = s.DeleteTeamAgent(ctx, uid)
		}()
		wg.Wait()
		switch {
		case insertErr == nil && errors.Is(deleteErr, store.ErrAgentReferenced):
			kept++
		case deleteErr == nil && errors.Is(insertErr, store.ErrMissing):
			deleted++
		default:
			t.Fatalf("round %d: insert %v, delete %v", i, insertErr, deleteErr)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM execution_participants p WHERE p.agent_id <> '' AND NOT EXISTS (SELECT 1 FROM agents a WHERE a.uid = p.agent_id)`); n != 0 {
		t.Fatalf("%d participants name a missing agent", n)
	}
	t.Logf("participant first: %d, delete first: %d", kept, deleted)
}

// A deactivated agent leaves the Team list and stays in the inactive one, also
// after its profile is saved again.
func TestDeactivatedAgentsStayInactiveWhenSavedAgain(t *testing.T) {
	ctx := t.Context()
	db := reopenTeam(t, filepath.Join(t.TempDir(), "team.sqlite"), nil)
	const uid = "00000000-0000-4000-8000-000000000001"
	saveAgent(t, db, uid, "andrew")
	if err := db.SetTeamAgentActive(ctx, uid, false); err != nil {
		t.Fatal(err)
	}
	saveAgent(t, db, uid, "andrew")
	active, err := db.TeamAgents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	inactive, err := db.InactiveTeamAgents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 0 || len(inactive) != 1 || inactive[0].ID != uid {
		t.Fatalf("active = %+v, inactive = %+v", active, inactive)
	}
}
