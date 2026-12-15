package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestWithTransactionRollsBackAPanickingCallback(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	boom := errors.New("transaction test panic")
	func() {
		defer func() {
			if recovered := recover(); recovered != boom {
				t.Errorf("got panic %v, want %v", recovered, boom)
			}
		}()
		err := withTransaction(ctx, db.db, func(tx *sql.Tx) error {
			role := models.Role{Name: "Ghost", Status: models.RoleStatusActive, CreatedAt: time.Now(), UpdatedAt: time.Now()}
			if err := role.Create(bind(tx).WithContext(ctx)); err != nil {
				return err
			}
			panic(boom)
		})
		t.Fatalf("callback returned instead of panicking: %v", err)
	}()
	roles, err := db.Roles(ctx)
	if err != nil || len(roles) != 0 {
		t.Fatalf("rolled-back role found or store unusable: %v, %v", roles, err)
	}
}

func TestWithTransactionKeepsTheCallbackError(t *testing.T) {
	cause := store.ErrStale
	err := withTransaction(context.Background(), openProjectStore(t).db, func(*sql.Tx) error { return cause })
	if !errors.Is(err, cause) {
		t.Fatalf("error = %v, want %v", err, cause)
	}
}

type seededTurn struct {
	Issue, Execution, Attempt, Participant, Session, Turn int64
}

func seedTurn(t *testing.T, db *Store, project int64, agent models.Agent, phase models.ExecutionPhase) seededTurn {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	issue := newIssue(project, "work")
	issue.AssigneeID = &agent.ID
	issueID, err := db.CreateIssue(ctx, issue)
	if err != nil {
		t.Fatal(err)
	}
	create := func(row interface{ Create(*gorm.DB) error }) {
		t.Helper()
		if err := row.Create(db.orm.WithContext(ctx)); err != nil {
			t.Fatal(err)
		}
	}
	execution := models.Execution{IssueID: issueID, Phase: phase, Version: 1, CreatedAt: now, UpdatedAt: now}
	create(&execution)
	attempt := models.ExecutionAttempt{ExecutionID: execution.ID, Number: 1, Status: models.AttemptStatusInProgress, CreatedAt: now, UpdatedAt: now}
	create(&attempt)
	participant := models.ExecutionParticipant{ExecutionID: execution.ID, AgentID: agent.ID, Username: agent.Username, Harness: agent.Harness, Duty: models.DutyAssignee, Workdir: "/work", CreatedAt: now, UpdatedAt: now}
	create(&participant)
	session := models.ExecutionSession{ParticipantID: participant.ID, Status: models.SessionStatusActive, Workdir: "/work", CreatedAt: now, UpdatedAt: now}
	create(&session)
	turn := models.ExecutionTurn{SessionID: session.ID, AttemptID: attempt.ID, Trigger: models.TurnTriggerStart, Status: models.TurnStatusSucceeded, CreatedAt: now, UpdatedAt: now, EndedAt: &now}
	create(&turn)
	return seededTurn{issueID, execution.ID, attempt.ID, participant.ID, session.ID, turn.ID}
}
