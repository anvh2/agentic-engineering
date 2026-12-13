package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

var (
	ErrMissing         = errors.New("record does not exist")
	ErrStale           = errors.New("write did not match the current record")
	ErrTurnRunning     = errors.New("a turn is already running")
	ErrUsernameTaken   = fmt.Errorf("the username belongs to another agent: %w", ErrStale)
	ErrAgentBusy       = errors.New("the agent is part of a running execution")
	ErrAgentReferenced = errors.New("the agent has work on record")
)

type Tx interface {
	Objectives
	Messages
	Turns
	Reviews
}

type TxStore interface {
	Tx
	Transaction(context.Context, func(Tx) error) error
}

type Objectives interface {
	SetGeneration(ctx context.Context, executionUID, generation string) error
	InsertParticipant(context.Context, runtimeapi.ParticipantDetail, time.Time) error
	FindObjective(context.Context, string) (runtimeapi.ObjectiveView, error)
	GetParticipantDetail(context.Context, string) (runtimeapi.ParticipantDetail, error)
	ListParticipantDetails(context.Context, string) ([]runtimeapi.ParticipantDetail, error)
	ListObjectiveParticipants(context.Context, string) ([]runtimeapi.Participant, error)
	SettleObjective(ctx context.Context, objectiveID string, at time.Time) error
	MarkObjectiveAccepted(ctx context.Context, objectiveID string, at time.Time) error
}

type Messages interface {
	RequireRecipient(context.Context, string, string) error
	FindMessageReplay(ctx context.Context, objectiveID, from, key string) (collaborationapi.Message, string, error)
	FindIssueMessageReplay(ctx context.Context, issueUID, key string) (collaborationapi.Message, error)
	InsertMessage(context.Context, MessageInsert) (int64, error)
	ReadCursor(context.Context, string) (int64, error)
	AdvanceReadCursor(context.Context, string, int64) error
	ListInbox(context.Context, runtimeapi.Principal, int64, int) ([]collaborationapi.Message, error)
	ListMessages(context.Context, string, int64, int) ([]collaborationapi.Message, error)
	HasHandoff(ctx context.Context, objectiveID string) (bool, error)
}

type Turns interface {
	FindTurnParticipant(context.Context, string) (TurnParticipant, error)
	FindActiveSession(context.Context, string) (TurnSession, error)
	InsertSession(context.Context, TurnSession) error
	RetireIdleSession(context.Context, string, time.Time) error
	InsertTurn(context.Context, TurnStart) error
	LinkExecutionRun(ctx context.Context, uid string, attempt int, turnID string, launch []byte) error
	FindLiveTurn(context.Context, runtimeapi.Principal) error
	FindTurnPrincipal(context.Context, string) (runtimeapi.Principal, error)
	UpdateNativeSession(ctx context.Context, turnID, nativeID string) error
	FinishTurn(context.Context, TurnFinish) error
	FailTurnSession(context.Context, string, time.Time) error
	InterruptRunningTurns(context.Context, time.Time) (int64, error)
	FindPreviousUsage(ctx context.Context, turnID, provider, model string) (string, error)
	ListSessionUsage(ctx context.Context, turnID, provider, model string) ([]observability.Usage, error)
	InsertUsage(context.Context, observability.Usage) error
	ListTurns(context.Context, string, int) ([]runtimeapi.TurnSummary, error)
	ObjectiveSpend(context.Context, string) (observabilityapi.SpendTotals, error)
}

type Reviews interface {
	FindReview(context.Context, string) (collaborationapi.Review, error)
	FindAssignee(context.Context, string) (string, error)
	ListReviews(context.Context, string) ([]collaborationapi.Review, error)
	CountReviewers(context.Context, string) (int, error)
	FindLatestVerdict(context.Context, string) (collmodel.Verdict, error)
}
