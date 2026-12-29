package runtime

import (
	"context"
	"sync"

	"github.com/go-logr/logr"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	memoryapi "github.com/anvh2/agentic-engineering/app/api/memory"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

type Service interface {
	BeginTurn(ctx context.Context, input exemodels.BeginTurnInput) (exemodels.TurnLease, error)
	FinishTurn(ctx context.Context, turnID int64, outcome exemodels.TurnOutcome) error
	RecordNativeSession(ctx context.Context, turnID int64, nativeID string) error
	ResumesSession(ctx context.Context, participantID int64, launch exemodels.SessionLaunch) (bool, error)
	SessionContinues(ctx context.Context, participantID int64, launch exemodels.SessionLaunch) (bool, error)
	AdoptSession(ctx context.Context, from, to int64) error
	RecordLostTurnUsage(ctx context.Context, turnID int64, report []agent.Usage) error
	RecoverInterrupted(ctx context.Context) (int, error)
	Authenticate(ctx context.Context, token string) (executionapi.Principal, error)
	Objective(ctx context.Context, principal executionapi.Principal) (executionapi.ObjectiveView, error)
	// Context is the running turn's access to the Project Memory of its
	// project. What it does there is kept with the turn.
	Context(ctx context.Context, principal executionapi.Principal) (memoryapi.Access, error)
}

type Store interface {
	Participant(ctx context.Context, id int64) (models.ExecutionParticipant, error)
	ActiveSession(ctx context.Context, participantID int64) (models.ExecutionSession, error)
	LatestSession(ctx context.Context, participantID int64) (models.ExecutionSession, error)
	LatestTurn(ctx context.Context, sessionID int64) (models.ExecutionTurn, error)
	CreateSession(ctx context.Context, session models.ExecutionSession) (int64, error)
	RetireIdleSession(ctx context.Context, id int64) error
	StartTurn(ctx context.Context, turn models.ExecutionTurn) (int64, error)
	LiveTurn(ctx context.Context, turnID int64) (executionapi.Principal, error)
	SetNativeSession(ctx context.Context, turnID int64, nativeID string) error
	FinishTurn(ctx context.Context, turn models.ExecutionTurn) error
	FailSession(ctx context.Context, turnID int64) error
	InterruptRunningTurns(ctx context.Context) (int64, error)
	Execution(ctx context.Context, id int64) (models.Execution, error)
	Issue(ctx context.Context, id int64) (workapi.Issue, error)
	Participants(ctx context.Context, executionID int64) ([]models.ExecutionParticipant, error)
}

type Usage interface {
	Report(ctx context.Context, turnID int64, report []agent.Usage) error
	Lost(ctx context.Context, turnID int64, report []agent.Usage) error
}

type service struct {
	store       Store
	usage       Usage
	memory      memoryapi.Turns
	log         logr.Logger
	credentials *credentialRegistry
	// committed holds turns whose terminal state is stored but whose later
	// steps (usage, session failure) have not all succeeded yet, so a retry of
	// FinishTurn redoes only those steps.
	committed sync.Map
}

// committedTurn is what a FinishTurn retry needs once the turn's terminal state
// is stored.
type committedTurn struct {
	failSession bool
	// usagePending is set while the turn's usage is not recorded.
	usagePending bool
	// usageRetries counts the retries that reported usage again.
	usageRetries int
}

// maxUsageRetries bounds how often a retry reports usage again. A report that
// still fails is left out: the turn then counts as without usage, which a hard
// budget refuses, instead of failing a turn whose work is stored.
const maxUsageRetries = 2

func New(store Store, usage Usage, memory memoryapi.Turns, log logr.Logger) Service {
	return &service{
		store:       store,
		usage:       usage,
		memory:      memory,
		log:         log,
		credentials: newCredentialRegistry(),
	}
}
