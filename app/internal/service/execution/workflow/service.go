package workflow

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-logr/logr"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	deliveryapi "github.com/anvh2/agentic-engineering/app/api/delivery"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	observabilityapi "github.com/anvh2/agentic-engineering/app/api/observability"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	defaultMaxReviewRounds = 3
	maxAttempts            = 3
	maxRequestKeyBytes     = 64
	maxCommands            = 500
)

type Service interface {
	Start(ctx context.Context, req executionapi.StartRequest) (executionapi.Execution, error)
	Stop(ctx context.Context, issueID int64) (executionapi.Execution, error)
	Accept(ctx context.Context, issueID int64, note string) (executionapi.Execution, error)
	// Integrate records in which branch the reviewed change of an issue is
	// found. It reads the repositories and never writes to them. at names a
	// commit of the branch; empty is its tip.
	Integrate(ctx context.Context, issueID int64, at string) ([]executionapi.IntegrationCheck, error)
	PreviewDelivery(ctx context.Context, issueID int64, policy models.DeliveryPolicy) (deliveryapi.PlanView, error)
	AcceptWithDelivery(ctx context.Context, issueID int64, note string, choice executionapi.DeliveryChoice) (executionapi.Execution, error)
	Comment(ctx context.Context, issueID int64, key, body string) (executionapi.CommentResult, error)
	SendConversationMessage(ctx context.Context, issueID int64, key, body string, attempt int, agentIDs []int64) (executionapi.CommentResult, error)
	LeadMessage(ctx context.Context, issueID int64, lead, to, key, body string) (executionapi.CommentResult, error)
	Get(ctx context.Context, issueID int64) (executionapi.Execution, error)
	List(ctx context.Context) ([]executionapi.Execution, error)
	IssueState(ctx context.Context, issueID int64) observabilityapi.IssueState
	WhileEditable(issueID int64, edit func() error) error
	WhileIdle(issueID int64, complete func() error) error
	TraceResolver(ctx context.Context) tracing.Resolver
	ExecutionChanged(executionID int64)
	Close(ctx context.Context) error
}

type Store interface {
	Issue(ctx context.Context, id int64) (workapi.Issue, error)
	Project(ctx context.Context, id int64) (projectapi.Project, error)
	AgentWithRole(ctx context.Context, id int64) (teamapi.Agent, error)
	AddIssueComment(ctx context.Context, issueID int64, comment models.IssueComment) (models.IssueComment, error)
	Execution(ctx context.Context, id int64) (models.Execution, error)
	Executions(ctx context.Context) ([]models.Execution, error)
	IssueExecutions(ctx context.Context, issueID int64) ([]models.Execution, error)
	Attempts(ctx context.Context, executionID int64) ([]models.ExecutionAttempt, error)
	AttemptByKey(ctx context.Context, key string) (models.ExecutionAttempt, error)
	NextAttemptNumber(ctx context.Context, issueID int64) (int, error)
	StartExecution(ctx context.Context, execution models.Execution, attempt models.ExecutionAttempt, cancelActive bool) (models.Execution, models.ExecutionAttempt, error)
	SaveExecution(ctx context.Context, execution models.Execution, attempt models.ExecutionAttempt) (models.Execution, models.ExecutionAttempt, error)
	Participant(ctx context.Context, id int64) (models.ExecutionParticipant, error)
	Participants(ctx context.Context, executionID int64) ([]models.ExecutionParticipant, error)
	SaveParticipants(ctx context.Context, participants []models.ExecutionParticipant) error
	CloseSessions(ctx context.Context, executionID int64) error
	WriteExecutionEvents(ctx context.Context, events []models.ExecutionEvent) error
	Turns(ctx context.Context, executionID int64, limit int) ([]executionapi.Turn, error)
	RecentExecutionEvents(ctx context.Context, executionID int64, limit int) ([]models.ExecutionEvent, error)
	ExecutionSpend(ctx context.Context, executionID int64) (observabilityapi.SpendTotals, error)
	SetMessageDeliveries(ctx context.Context, messageID int64, deliveries []models.MessageDelivery) error
	Reviews(ctx context.Context, executionID int64) ([]models.Message, error)
	Messages(ctx context.Context, executionID, afterID int64, limit int) ([]models.Message, error)
	Settings(ctx context.Context) (models.Settings, error)
}

type Turns interface {
	RunTurn(context.Context, exemodels.TurnRequest) (exemodels.TurnReport, error)
}

type Mailbox interface {
	PostHumanMessage(ctx context.Context, issueID int64, to, body, key string) (models.Message, error)
	UnreadMessages(ctx context.Context, participantID int64, maxBytes int) (collaborationapi.MessagePage, error)
	MarkFetched(ctx context.Context, participantID, messageID int64) error
	HandOff(ctx context.Context, input collaborationapi.HandoffInput) error
	PostLeadMessage(ctx context.Context, issueID int64, lead, to, body, key string) (models.Message, error)
	PostNotice(ctx context.Context, executionID, attemptID int64, key, body string) error
}

type Runtime interface {
	ResumesSession(ctx context.Context, participantID int64, launch exemodels.SessionLaunch) (bool, error)
	SessionContinues(ctx context.Context, participantID int64, launch exemodels.SessionLaunch) (bool, error)
	AdoptSession(ctx context.Context, from, to int64) error
	RecordLostTurnUsage(ctx context.Context, turnID int64, report []agent.Usage) error
}

type Deliveries interface {
	Preview(ctx context.Context, handoff exemodels.DeliveryHandoff) (deliveryapi.PlanView, error)
	Prepare(ctx context.Context, handoff exemodels.DeliveryHandoff) error
	Resume(ctx context.Context, attemptID int64) error
	OnCompleted(fn func(issueID, attemptID int64, policy models.DeliveryPolicy))
}

// Memory brings a context manifest up to date before an execution freezes it.
type Memory interface {
	Refresh(ctx context.Context, projectID int64, manifest models.ContextManifest) models.ContextManifest
}

type HarnessResolver func(ctx context.Context, harness models.Harness, model string) (agent.Binary, string, error)

type Config struct {
	Store           Store
	Turns           Turns
	Runtime         Runtime
	Mailbox         Mailbox
	Events          *store.EventWriter
	Context         *runtime.ContextBuilder
	Launcher        *runtime.Launcher
	Harness         HarnessResolver
	EvidenceDir     string
	ProbeTimeout    time.Duration
	Notify          func(issueID int64)
	Log             logr.Logger
	MaxReviewRounds int
	Limits          TurnLimits
	Tracer          *tracing.Recorder
	Deliveries      Deliveries
	Memory          Memory
}

type service struct {
	store       Store
	turns       Turns
	runtime     Runtime
	mailbox     Mailbox
	events      *store.EventWriter
	builder     *runtime.ContextBuilder
	launcher    *runtime.Launcher
	harness     HarnessResolver
	evidenceDir string
	memory      Memory
	notify      func(int64)
	log         logr.Logger
	maxRounds   int
	limits      TurnLimits
	probe       time.Duration
	tracer      *tracing.Recorder
	deliveries  Deliveries

	ctx        context.Context
	cancel     context.CancelFunc
	workers    int
	done       chan struct{}
	doneClosed bool

	worktreeMu sync.Mutex

	mu         sync.Mutex
	executions map[int64]*execution
	closing    bool

	changedMu     sync.Mutex
	changed       map[int64]struct{}
	changedSignal chan struct{}
}

func New(ctx context.Context, cfg Config) (Service, error) {
	if cfg.Store == nil || cfg.Turns == nil || cfg.Runtime == nil || cfg.Mailbox == nil || cfg.Events == nil || cfg.Context == nil || cfg.Launcher == nil || cfg.Harness == nil || cfg.Memory == nil {
		return nil, errors.New("workflow service requires store, turns, runtime, mailbox, events, context builder, launcher, harness and memory")
	}
	if !filepath.IsAbs(cfg.EvidenceDir) {
		return nil, errors.New("workflow evidence directory must be absolute")
	}
	if cfg.MaxReviewRounds <= 0 {
		cfg.MaxReviewRounds = defaultMaxReviewRounds
	}
	if cfg.ProbeTimeout <= 0 {
		cfg.ProbeTimeout = 5 * time.Second
	}
	if cfg.Notify == nil {
		cfg.Notify = func(int64) {}
	}
	s := &service{
		changed:       map[int64]struct{}{},
		changedSignal: make(chan struct{}, 1),

		store:       cfg.Store,
		turns:       cfg.Turns,
		runtime:     cfg.Runtime,
		mailbox:     cfg.Mailbox,
		events:      cfg.Events,
		builder:     cfg.Context,
		launcher:    cfg.Launcher,
		harness:     cfg.Harness,
		evidenceDir: cfg.EvidenceDir,
		memory:      cfg.Memory,
		notify:      cfg.Notify,
		log:         cfg.Log,
		maxRounds:   cfg.MaxReviewRounds,
		limits:      cfg.Limits.withDefaults(),
		probe:       cfg.ProbeTimeout,
		tracer:      cfg.Tracer,
		deliveries:  cfg.Deliveries,
		executions:  map[int64]*execution{},
		done:        make(chan struct{}),
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	if s.deliveries != nil {
		s.deliveries.OnCompleted(s.retireDelivered)
	}
	if err := s.interruptStale(ctx); err != nil {
		s.cancel()
		return nil, err
	}
	s.workers++
	go s.publishChanges()
	return s, nil
}

func (s *service) Close(ctx context.Context) error {
	s.mu.Lock()
	s.closing = true
	for _, e := range s.executions {
		if e.running {
			e.setCause(models.ExecutionCauseShutdown)
		}
	}
	s.cancel()
	s.closeDoneLocked()
	s.mu.Unlock()
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *service) closeDoneLocked() {
	if s.closing && s.workers == 0 && !s.doneClosed {
		close(s.done)
		s.doneClosed = true
	}
}

func (s *service) finishWorker() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.workers--
	s.closeDoneLocked()
}
