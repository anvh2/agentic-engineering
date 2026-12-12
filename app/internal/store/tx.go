// Package store defines the persistence contracts of the application. Tx is
// what one write transaction of an execution can reach; the SQLite adapter
// binds all of its operations to the same connection.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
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

// Tx is the set of operations available inside one write transaction.
type Tx interface {
	Objectives
	Messages
	Turns
	Reviews
}

// TxStore runs Tx operations directly or inside one transaction.
type TxStore interface {
	Tx
	Transaction(context.Context, func(Tx) error) error
}

type Objectives interface {
	// InsertGeneration makes a new generation the current one of the execution,
	// not accepted. The execution's later checkpoints carry the same generation.
	InsertGeneration(ctx context.Context, executionUID, generation string) error
	InsertParticipant(context.Context, coordination.ParticipantRecord, time.Time) error
	// FindObjective reads a generation of an execution. Its status is derived:
	// ACTIVE while it is the execution's current generation and was not
	// accepted, DONE once the Director accepted it, CANCELLED when a fresh start
	// replaced it.
	FindObjective(context.Context, string) (coordination.ObjectiveView, error)
	GetParticipantRecord(context.Context, string) (coordination.ParticipantRecord, error)
	ListParticipantRecords(context.Context, string) ([]coordination.ParticipantRecord, error)
	ListObjectiveParticipants(context.Context, string) ([]coordination.Participant, error)
	// SettleObjective closes the sessions of a generation whose execution is
	// over for good. It refuses with ErrStale while a turn of the generation
	// runs, and does nothing for a generation already settled.
	SettleObjective(ctx context.Context, objectiveID string, at time.Time) error
	// MarkObjectiveAccepted records the Director's acceptance of the execution's
	// current generation. It does nothing when already recorded.
	MarkObjectiveAccepted(ctx context.Context, objectiveID string, at time.Time) error
}

type Messages interface {
	RequireRecipient(context.Context, string, string) error
	FindMessageReplay(ctx context.Context, objectiveID, from, key string) (collmodel.Message, string, error)
	// FindIssueMessageReplay finds the Director message a client request already
	// created anywhere in an issue conversation.
	FindIssueMessageReplay(ctx context.Context, issueUID, key string) (collmodel.Message, error)
	InsertMessage(context.Context, collmodel.MessageInsert) (int64, error)
	ReadCursor(context.Context, string) (int64, error)
	AdvanceReadCursor(context.Context, string, int64) error
	ListInbox(context.Context, coordination.Principal, int64, int) ([]collmodel.Message, error)
	ListMessages(context.Context, string, int64, int) ([]collmodel.Message, error)
	// HasHandoff reports whether the runtime handed an assignee's work to the
	// reviewer in the objective.
	HasHandoff(ctx context.Context, objectiveID string) (bool, error)
}

type Turns interface {
	FindTurnParticipant(context.Context, string) (coordination.TurnParticipant, error)
	FindActiveSession(context.Context, string) (coordination.TurnSession, error)
	InsertSession(context.Context, coordination.TurnSession) error
	RetireIdleSession(context.Context, string, time.Time) error
	InsertTurn(context.Context, coordination.TurnStart) error
	LinkExecutionRun(ctx context.Context, uid string, attempt int, turnID string, launch []byte) error
	// FindLiveTurn reports ErrMissing unless the principal's turn is running in
	// an active session of an active generation.
	FindLiveTurn(context.Context, coordination.Principal) error
	// FindTurnPrincipal resolves a running turn of an active session and
	// generation to its scoped principal.
	FindTurnPrincipal(context.Context, string) (coordination.Principal, error)
	UpdateNativeSession(ctx context.Context, turnID, nativeID string) error
	FinishTurn(context.Context, coordination.TurnFinish) error
	FailTurnSession(context.Context, string, time.Time) error
	InterruptRunningTurns(context.Context, time.Time) (int64, error)
	FindPreviousUsage(ctx context.Context, turnID, provider, model string) (string, error)
	// ListSessionUsage returns the usage rows of one provider model recorded by
	// the earlier turns of the turn's session, oldest first.
	ListSessionUsage(ctx context.Context, turnID, provider, model string) ([]observability.UsageRecord, error)
	InsertUsage(context.Context, observability.UsageRecord) error
	ListTurns(context.Context, string, int) ([]coordination.TurnSummary, error)
	// ObjectiveSpend aggregates every recorded usage row of an objective.
	ObjectiveSpend(context.Context, string) (observability.SpendTotals, error)
}

type Reviews interface {
	FindReview(context.Context, string) (collmodel.Review, error)
	FindAssignee(context.Context, string) (string, error)
	ListReviews(context.Context, string) ([]collmodel.Review, error)
	CountReviewers(context.Context, string) (int, error)
	FindLatestVerdict(context.Context, string) (collmodel.Verdict, error)
}
