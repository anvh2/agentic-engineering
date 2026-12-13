package workflow

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"time"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/go-logr/logr"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"

	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	defaultMaxReviewRounds = 3
	maxActivity            = 1000
	maxCommands            = 500
	maxAttempts            = 3
	maxRequestIDBytes      = 64
	defaultHeartbeat       = 30 * time.Second
)

type Turns interface {
	RunTurn(context.Context, runtimeapi.TurnRequest) (runtimeapi.TurnReport, error)
}

type Runtime interface {
	CreateObjective(ctx context.Context, in runtimeapi.ObjectiveInput) (runtimeapi.CreatedObjective, error)
	ListTurns(ctx context.Context, objectiveID string, limit int) ([]runtimeapi.TurnSummary, error)
	ObjectiveSpend(ctx context.Context, objectiveID string) (observabilityapi.SpendTotals, error)
	ResumesSession(ctx context.Context, participantID string, launch runtimeapi.SessionLaunch) (bool, error)
	RecordLostTurnUsage(ctx context.Context, turnID string, report []agent.Usage) error
	SettleObjective(ctx context.Context, objectiveID string) error
	SettleAccepted(ctx context.Context, objectiveID string) error
	AcceptObjective(ctx context.Context, objectiveID, approvedReview string) error
	ObjectiveStatus(ctx context.Context, objectiveID string) (string, error)
}

type Mailbox interface {
	PostIssueMessage(ctx context.Context, objectiveID, to, body, idempotencyKey string, binding store.MessageBinding) (collaborationapi.Message, error)
	ListMessages(ctx context.Context, objectiveID string, after int64, limit int) ([]collaborationapi.Message, error)
	ListReviews(ctx context.Context, objectiveID string) ([]collaborationapi.Review, error)
	HandOff(ctx context.Context, in collaborationapi.HandoffInput) error
	UnreadMessages(ctx context.Context, participantID string, maxBytes int) (collaborationapi.MessagePage, error)
	MarkFetched(ctx context.Context, participantID string, seq int64) error
}

type Records interface {
	store.Executions
	SaveMessageDeliveries(context.Context, []collmodel.MessageDelivery) error
}

type Agents interface {
	List(context.Context) ([]teamapi.Profile, error)
}

type HarnessResolver func(ctx context.Context, harness, model string) (agent.Binary, string, error)

type Config struct {
	Turns           Turns
	Runtime         Runtime
	Mailbox         Mailbox
	Board           BoardStore
	Durable         Records
	Events          *store.EventWriter
	Agents          Agents
	Context         *runtime.ContextBuilder
	Knowledge       runtimeapi.KnowledgeLoader
	Harness         HarnessResolver
	EvidenceDir     string
	Heartbeat       time.Duration
	ProbeTimeout    time.Duration
	Notify          func(issueID string)
	Log             logr.Logger
	MaxReviewRounds int
	Limits          TurnLimits
	Tracer          *tracing.Recorder
	Settings        func(context.Context) (configuration.DesktopSettings, error)
	Deliveries      Deliveries
	RolePreferences runtimeapi.RolePreferences
}

type Service struct {
	turns          Turns
	runtime        Runtime
	mailbox        Mailbox
	board          BoardStore
	durable        Records
	events         *store.EventWriter
	agents         Agents
	contextBuilder *runtime.ContextBuilder
	knowledge      runtimeapi.KnowledgeLoader
	harness        HarnessResolver
	evidenceDir    string
	notify         func(string)
	log            logr.Logger
	maxRounds      int
	limits         TurnLimits
	heartbeat      time.Duration
	probeTimeout   time.Duration
	tracer         *tracing.Recorder
	settings       func(context.Context) (configuration.DesktopSettings, error)
	launcher       *runtime.Launcher
	deliveries     Deliveries

	ctx        context.Context
	cancel     context.CancelFunc
	workers    int
	done       chan struct{}
	doneClosed bool

	worktreeMu sync.Mutex

	mu          sync.Mutex
	executions  map[string]*execution
	quarantined map[string]workflowapi.Execution
	closing     bool

	changedMu         sync.Mutex
	changedObjectives map[string]struct{}
	objectiveSignal   chan struct{}
}

func New(ctx context.Context, cfg Config) (*Service, error) {
	if cfg.Turns == nil || cfg.Runtime == nil || cfg.Mailbox == nil || cfg.Board == nil || cfg.Durable == nil || cfg.Events == nil || cfg.Agents == nil || cfg.Context == nil || cfg.Knowledge == nil || cfg.Harness == nil {
		return nil, errors.New("issue service requires turns, runtime, mailbox, agents, context builder, knowledge and harness")
	}
	if !filepath.IsAbs(cfg.EvidenceDir) {
		return nil, errors.New("issue evidence directory must be absolute")
	}
	if cfg.MaxReviewRounds <= 0 {
		cfg.MaxReviewRounds = defaultMaxReviewRounds
	}
	if cfg.ProbeTimeout <= 0 {
		cfg.ProbeTimeout = 5 * time.Second
	}
	if cfg.Heartbeat <= 0 {
		cfg.Heartbeat = defaultHeartbeat
	}
	if cfg.Notify == nil {
		cfg.Notify = func(string) {}
	}
	s := &Service{
		tracer:         cfg.Tracer,
		settings:       cfg.Settings,
		launcher:       runtime.NewLauncher(cfg.Settings, cfg.RolePreferences),
		deliveries:     cfg.Deliveries,
		turns:          cfg.Turns,
		runtime:        cfg.Runtime,
		mailbox:        cfg.Mailbox,
		board:          cfg.Board,
		durable:        cfg.Durable,
		events:         cfg.Events,
		agents:         cfg.Agents,
		contextBuilder: cfg.Context,
		knowledge:      cfg.Knowledge,
		harness:        cfg.Harness,
		evidenceDir:    cfg.EvidenceDir,
		notify:         cfg.Notify,
		log:            cfg.Log,
		maxRounds:      cfg.MaxReviewRounds,
		limits:         cfg.Limits.withDefaults(),
		heartbeat:      cfg.Heartbeat,
		probeTimeout:   cfg.ProbeTimeout,
		executions:     map[string]*execution{},
		quarantined:    map[string]workflowapi.Execution{},
		done:           make(chan struct{}),

		changedObjectives: map[string]struct{}{},
		objectiveSignal:   make(chan struct{}, 1),
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	if err := s.restoreExecutions(ctx); err != nil {
		s.cancel()
		return nil, err
	}
	s.mu.Lock()
	s.workers++
	s.mu.Unlock()
	go s.refreshObjectives()
	return s, nil
}

func (s *Service) Close(ctx context.Context) error {
	s.mu.Lock()
	s.closing = true
	for _, e := range s.executions {
		if e.running {
			e.setCauseLocked(workflowapi.CauseShutdown)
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

func (s *Service) closeDoneLocked() {
	if s.closing && s.workers == 0 && !s.doneClosed {
		close(s.done)
		s.doneClosed = true
	}
}
