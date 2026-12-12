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

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func attributionStore(t *testing.T) (*sql.DB, *Coordination) {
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
	at := "'2026-12-01T00:00:00Z'"
	for _, statement := range []string{
		"INSERT INTO projects(id,name,created_at) VALUES ('p','Project'," + at + ")",
		"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('o1','p','T','ACTIVE',0," + at + "," + at + "),('o2','p','T','ACTIVE',0," + at + "," + at + ")",
	} {
		exec(t, db, statement)
	}
	return db, NewCoordination(db)
}

func saveAgent(t *testing.T, s *Coordination, uid, username string) {
	t.Helper()
	profile := team.Profile{ID: uid, Name: username, Username: username, Role: "Developer", Harness: team.HarnessClaude,
		Model: "sonnet", Effort: "high", Languages: []string{"go"}, Assigned: []string{}, AssignedGroups: []string{}}
	if err := s.SaveTeamAgents(context.Background(), []team.Profile{profile}, false); err != nil {
		t.Fatal(err)
	}
}

func insertParticipant(s *Coordination, id, objective, username, agentID string) error {
	return s.Transaction(context.Background(), func(tx store.Coordination) error {
		return tx.InsertParticipant(context.Background(), coordination.ParticipantRecord{
			ID: id, ObjectiveID: objective, Username: username, Agent: "CLAUDE", AgentID: agentID, Name: username,
			Role: "Developer", Duty: coordination.DutyAssignee, Model: "sonnet", Workdir: "/w",
		}, time.Now())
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
		"INSERT INTO sessions(id,participant_id,workdir,state,created_at) VALUES ('s1','ann1','/w','CLOSED'," + at + "),('s2','ann2','/w','ACTIVE'," + at + "),('s3','solo','/w','CLOSED'," + at + ")",
		"INSERT INTO turns(id,session_id,seq,trigger,prompt,state,started_at,ended_at) VALUES " +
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
	if n := count(t, db, `SELECT count(*) FROM participants p WHERE p.agent_id <> '' AND NOT EXISTS (SELECT 1 FROM agents a WHERE a.uid = p.agent_id)`); n != 0 {
		t.Fatalf("%d participants name a missing agent", n)
	}
	t.Logf("participant first: %d, delete first: %d", kept, deleted)
}
