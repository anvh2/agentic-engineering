// Package store defines persistence operations used across a coordination
// transaction. The SQLite adapter binds all operations to the same connection.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
)

var (
	ErrMissing     = errors.New("record does not exist")
	ErrStale       = errors.New("write did not match the current record")
	ErrTurnRunning = errors.New("a turn is already running")
	// ErrUsernameTaken is the stale write that another agent's username causes.
	ErrUsernameTaken = fmt.Errorf("the username belongs to another agent: %w", ErrStale)
	// ErrAgentBusy means an execution that uses the agent is running.
	ErrAgentBusy = errors.New("the agent is part of a running execution")
	// ErrAgentReferenced means issues, runs or chats on record refer to the agent.
	ErrAgentReferenced = errors.New("the agent has work on record")
)

type Coordination interface {
	Objectives
	Messages
	Tasks
	Turns
	Reviews
}

type TransactionalCoordination interface {
	Coordination
	Transaction(context.Context, func(Coordination) error) error
}

type Objectives interface {
	InsertProject(context.Context, coordination.Project, time.Time) error
	RequireProject(context.Context, string) error
	InsertObjective(context.Context, coordination.Objective, time.Time) error
	FindObjective(context.Context, string) (coordination.ObjectiveView, error)
	InsertParticipant(context.Context, coordination.ParticipantRecord, time.Time) error
	GetParticipantRecord(context.Context, string) (coordination.ParticipantRecord, error)
	ListParticipantRecords(context.Context, string) ([]coordination.ParticipantRecord, error)
	ListObjectiveParticipants(context.Context, string) ([]coordination.Participant, error)
	PendingWakeParticipants(context.Context, int) ([]coordination.ParticipantRecord, error)
	// SettleObjective ends an ACTIVE objective as DONE or CANCELLED and closes
	// the sessions of its participants. It refuses with ErrStale while a turn of
	// the objective runs, and does nothing for an objective already settled.
	SettleObjective(ctx context.Context, objectiveID, status string, at time.Time) error
}

type Messages interface {
	RequireRecipient(context.Context, string, string) error
	FindMessageReplay(ctx context.Context, objectiveID, from, key string) (coordination.Message, string, error)
	// FindIssueMessageReplay finds the Director message a client request already
	// created anywhere in an issue conversation.
	FindIssueMessageReplay(ctx context.Context, issueUID, key string) (coordination.Message, error)
	InsertMessage(context.Context, coordination.MessageInsert) (int64, error)
	ReadCursor(context.Context, string) (int64, error)
	AdvanceReadCursor(context.Context, string, int64) error
	ListInbox(context.Context, coordination.Principal, int64, int) ([]coordination.Message, error)
	ListMessages(context.Context, string, int64, int) ([]coordination.Message, error)
}

type Tasks interface {
	ListTasks(context.Context, string) ([]coordination.Task, error)
	FindTask(ctx context.Context, objectiveID, taskID string) (coordination.Task, error)
	InsertTask(context.Context, coordination.Task) error
	UpdateTask(context.Context, coordination.Task) error
	CountSubmittedTasks(context.Context, string) (int, error)
}

type Turns interface {
	FindTurnParticipant(context.Context, string) (coordination.TurnParticipant, error)
	CountWake(context.Context, string) error
	FindActiveSession(context.Context, string) (coordination.TurnSession, error)
	InsertSession(context.Context, coordination.TurnSession) error
	RetireIdleSession(context.Context, string, time.Time) error
	InsertTurn(context.Context, coordination.TurnStart) error
	CaptureTurnAgent(context.Context, string) error
	LinkExecutionRun(ctx context.Context, uid string, attempt int, turnID string, launch []byte) error
	InsertTurnToken(ctx context.Context, turnID, digest string, deadline time.Time) error
	RecordWakeCursor(context.Context, string) error
	LiveTurnExpiration(context.Context, coordination.Principal) (time.Time, error)
	UpdateNativeSession(ctx context.Context, turnID, nativeID string) error
	FinishTurn(context.Context, coordination.TurnFinish) error
	RevokeTurnToken(context.Context, string, time.Time) error
	FailTurnSession(context.Context, string, time.Time) error
	RevokeInterruptedTokens(context.Context, time.Time) error
	InterruptRunningTurns(context.Context, time.Time) (int64, error)
	FindTurnToken(context.Context, string) (coordination.Principal, time.Time, error)
	// FindSessionTurn resolves a session to the principal of its currently
	// running turn, and to nothing between turns.
	FindSessionTurn(context.Context, string) (coordination.Principal, time.Time, error)
	FindPreviousUsage(ctx context.Context, turnID, provider, model string) (string, error)
	// ListSessionUsage returns the usage rows of one provider model recorded by
	// the earlier turns of the turn's session, oldest first.
	ListSessionUsage(ctx context.Context, turnID, provider, model string) ([]coordination.UsageRecord, error)
	InsertUsage(context.Context, coordination.UsageRecord) error
	ListTurns(context.Context, string, int) ([]coordination.TurnSummary, error)
	// ObjectiveSpend aggregates every recorded usage row of an objective.
	ObjectiveSpend(context.Context, string) (coordination.SpendTotals, error)
}

type Reviews interface {
	FindReview(context.Context, string) (coordination.Review, error)
	FindAssignee(context.Context, string) (string, error)
	InsertReview(context.Context, string, coordination.Review) error
	ListReviews(context.Context, string) ([]coordination.Review, error)
	CountReviewers(context.Context, string) (int, error)
	FindLatestVerdict(context.Context, string) (coordination.Verdict, error)
}
