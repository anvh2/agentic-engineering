package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type liveTurn struct {
	Issue, Execution, Attempt, Participant, Session, Turn int64
	Agent                                                 models.Agent
}

func startTurn(t *testing.T, db *Store) liveTurn {
	t.Helper()
	ctx := context.Background()
	started := startExecution(t, db, seedProject(t, db, "ONE"), false)
	agent := seedAgent(t, db, "dev")
	if err := db.SaveParticipants(ctx, []models.ExecutionParticipant{participantOf(started, agent, models.DutyAssignee)}); err != nil {
		t.Fatal(err)
	}
	participants, err := db.Participants(ctx, started.Execution.ID)
	if err != nil || len(participants) != 1 {
		t.Fatalf("participants = %+v, %v", participants, err)
	}
	session, err := db.CreateSession(ctx, models.ExecutionSession{ParticipantID: participants[0].ID, Workdir: "/work/dev", NativeSessionID: ""})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := db.StartTurn(ctx, models.ExecutionTurn{SessionID: session, AttemptID: started.Attempt.ID, Trigger: models.TurnTriggerStart, Prompt: "go",
		Metadata: models.TurnMetadata{Launch: models.TurnLaunch{Model: "gpt", Effort: "high", LaunchProfile: "native"}}})
	if err != nil {
		t.Fatal(err)
	}
	return liveTurn{started.Issue, started.Execution.ID, started.Attempt.ID, participants[0].ID, session, turn, agent}
}

func TestATurnRunsOnceFinishesOnceAndLeavesNoLivePrincipal(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	live := startTurn(t, db)

	principal, err := db.LiveTurn(ctx, live.Turn)
	if err != nil {
		t.Fatal(err)
	}
	if principal.ExecutionID != live.Execution || principal.AttemptID != live.Attempt || principal.ParticipantID != live.Participant ||
		principal.Username != "dev" || principal.Duty != models.DutyAssignee || principal.Harness != models.HarnessCodex || principal.AgentName != "dev" || principal.AgentID != live.Agent.ID {
		t.Fatalf("principal = %+v", principal)
	}
	if _, err := db.StartTurn(ctx, models.ExecutionTurn{SessionID: live.Session, AttemptID: live.Attempt, Trigger: models.TurnTriggerWake}); !errors.Is(err, store.ErrTurnRunning) {
		t.Fatalf("a second running turn = %v", err)
	}
	if err := db.SetNativeSession(ctx, live.Turn, "native-1"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetNativeSession(ctx, live.Turn, "native-2"); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a different native session id = %v", err)
	}
	exit := 0
	finished := models.ExecutionTurn{ID: live.Turn, Status: models.TurnStatusSucceeded, FinalText: "done",
		Metadata: models.TurnMetadata{Launch: models.TurnLaunch{Model: "gpt"}, ExitCode: &exit, ToolFailures: 2, LogPath: "/log", LogChecksum: "sum"}}
	if err := db.FinishTurn(ctx, finished); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishTurn(ctx, finished); !errors.Is(err, store.ErrStale) {
		t.Fatalf("finishing twice = %v", err)
	}
	if _, err := db.LiveTurn(ctx, live.Turn); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("a finished turn is not live: %v", err)
	}
	var turn models.ExecutionTurn
	if err := models.NewExecutionTurnQuerySet(ctx, db.orm).IDEq(live.Turn).One(&turn); err != nil {
		t.Fatal(err)
	}
	if turn.Status != models.TurnStatusSucceeded || turn.FinalText != "done" || turn.EndedAt == nil || turn.Metadata.ToolFailures != 2 || *turn.Metadata.ExitCode != 0 {
		t.Fatalf("turn = %+v", turn)
	}
	if latest, err := db.LatestTurn(ctx, live.Session); err != nil || latest.ID != live.Turn {
		t.Fatalf("latest = %+v, %v", latest, err)
	}
	if _, err := db.StartTurn(ctx, models.ExecutionTurn{SessionID: live.Session, AttemptID: live.Attempt, Trigger: models.TurnTriggerWake}); err != nil {
		t.Fatalf("a new turn after the last one finished = %v", err)
	}
}

func TestATurnCannotUseAnAttemptOfAnotherExecution(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	live := startTurn(t, db)
	if err := db.FinishTurn(ctx, models.ExecutionTurn{ID: live.Turn, Status: models.TurnStatusSucceeded}); err != nil {
		t.Fatal(err)
	}
	other := startExecution(t, db, seedProject(t, db, "TWO"), false)
	_, err := db.StartTurn(ctx, models.ExecutionTurn{SessionID: live.Session, AttemptID: other.Attempt.ID, Trigger: models.TurnTriggerWake})
	if !errors.Is(err, store.ErrStale) {
		t.Fatalf("a turn on another execution's attempt = %v", err)
	}
}

func TestSessionsRetireOnlyWhenIdleAndCloseWhenTheExecutionSettles(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	live := startTurn(t, db)
	if err := db.RetireIdleSession(ctx, live.Session); !errors.Is(err, store.ErrStale) {
		t.Fatalf("retiring a session with a running turn = %v", err)
	}
	if err := db.CloseSessions(ctx, live.Execution); !errors.Is(err, store.ErrStale) {
		t.Fatalf("closing sessions with a running turn = %v", err)
	}
	if err := db.FinishTurn(ctx, models.ExecutionTurn{ID: live.Turn, Status: models.TurnStatusFailed}); err != nil {
		t.Fatal(err)
	}
	if err := db.FailSession(ctx, live.Turn); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ActiveSession(ctx, live.Participant); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("a failed session is not active: %v", err)
	}
	session, err := db.CreateSession(ctx, models.ExecutionSession{ParticipantID: live.Participant, Workdir: "/work/dev"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CloseSessions(ctx, live.Execution); err != nil {
		t.Fatal(err)
	}
	var status models.SessionStatus
	if err := db.db.QueryRowContext(ctx, `SELECT status FROM execution_sessions WHERE id = ?`, session).Scan(&status); err != nil || status != models.SessionStatusClosed {
		t.Fatalf("session status = %s, %v", status, err)
	}
}

func TestInterruptRunningTurnsRecordsTheReasonAndTheLastEventTime(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	live := startTurn(t, db)
	last := time.Now().UTC().Add(time.Second)
	event := models.ExecutionEvent{TurnID: live.Turn, Sequence: 1, Kind: "text", OccurredAt: last}
	if err := db.WriteExecutionEvents(ctx, []models.ExecutionEvent{event}); err != nil {
		t.Fatal(err)
	}
	interrupted, err := db.InterruptRunningTurns(ctx)
	if err != nil || interrupted != 1 {
		t.Fatalf("interrupted = %d, %v", interrupted, err)
	}
	var turn models.ExecutionTurn
	if err := models.NewExecutionTurnQuerySet(ctx, db.orm).IDEq(live.Turn).One(&turn); err != nil {
		t.Fatal(err)
	}
	if turn.Status != models.TurnStatusInterrupted || turn.Metadata.NativeError != "application stopped during the turn" ||
		turn.EndedAt == nil || turn.EndedAt.Sub(last).Abs() > time.Millisecond || turn.Metadata.Launch.Model != "gpt" {
		t.Fatalf("turn = %+v", turn)
	}
	if again, err := db.InterruptRunningTurns(ctx); err != nil || again != 0 {
		t.Fatalf("a second sweep = %d, %v", again, err)
	}
}

func TestTurnsListNewestFirstWithTheirParticipantAttemptAndUsage(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	live := startTurn(t, db)
	cost := int64(1500)
	usage := models.Usage{TurnID: &live.Turn, Harness: models.HarnessCodex, Model: "gpt", CostMicroUSD: &cost,
		CostKind: models.UsageCostKindEstimated, Coverage: models.UsageCoverageComplete, NormalizationVersion: 1}
	if err := db.SaveUsage(ctx, usage); err != nil {
		t.Fatal(err)
	}
	if err := db.SetNativeSession(ctx, live.Turn, "native-1"); err != nil {
		t.Fatal(err)
	}
	turns, err := db.Turns(ctx, live.Execution, 10)
	if err != nil || len(turns) != 1 {
		t.Fatalf("turns = %+v, %v", turns, err)
	}
	got := turns[0]
	if got.ID != live.Turn || got.Participant.Username != "dev" || got.NativeSessionID != "native-1" || got.AttemptNumber != 1 ||
		len(got.Usage) != 1 || *got.Usage[0].CostMicroUSD != 1500 {
		t.Fatalf("turn = %+v", got)
	}
	if none, err := db.Turns(ctx, 999, 10); err != nil || len(none) != 0 {
		t.Fatalf("another execution = %+v, %v", none, err)
	}
}
