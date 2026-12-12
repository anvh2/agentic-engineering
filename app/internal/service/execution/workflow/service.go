package workflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	collaboration "github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	defaultMaxReviewRounds = 3
	maxActivity            = 1000
	maxCommands            = 500
	maxAttempts            = 3
	maxRequestIDBytes      = 64
	// defaultHeartbeat bounds how stale a running turn's saved counters can be.
	// Commands and activity do not depend on it: recovery rebuilds them from the
	// event journal (TestAbruptTerminationRecovery runs without a heartbeat),
	// and the end of every turn saves the whole execution.
	defaultHeartbeat = 30 * time.Second
)

// Turns runs native turns.
type Turns interface {
	RunTurn(context.Context, execruntime.TurnRequest) (execruntime.TurnReport, error)
}

// Runtime is the execution runtime's record of an execution's generations:
// their participants, native sessions, turns and acceptance.
type Runtime interface {
	CreateObjective(ctx context.Context, in execruntime.ObjectiveInput) (execruntime.ObjectiveRecord, error)
	ListTurns(ctx context.Context, objectiveID string, limit int) ([]runtimemodel.TurnSummary, error)
	ObjectiveSpend(ctx context.Context, objectiveID string) (observability.SpendTotals, error)
	ResumesSession(ctx context.Context, participantID string, launch execruntime.SessionLaunch) (bool, error)
	// RecordLostTurnUsage stores the usage of an interrupted turn read from the
	// harness's record; see runtime.Service.RecordLostTurnUsage.
	RecordLostTurnUsage(ctx context.Context, turnID string, report []agent.Usage) error
	// SettleObjective closes the sessions of a generation that is over for
	// good; see runtime.Service.SettleObjective.
	SettleObjective(ctx context.Context, objectiveID string) error
	// SettleAccepted records the acceptance of an execution whose objective was
	// left open, and settles it; see runtime.Service.SettleAccepted.
	SettleAccepted(ctx context.Context, objectiveID string) error
	// AcceptObjective records the Director's acceptance of an approved review;
	// ObjectiveStatus reads it back after a restart. See runtime.Service.
	AcceptObjective(ctx context.Context, objectiveID, approvedReview string) error
	ObjectiveStatus(ctx context.Context, objectiveID string) (string, error)
}

// Mailbox is the conversation between the participants of a generation and the
// Director.
type Mailbox interface {
	// PostIssueMessage writes a Director message of the issue conversation, once
	// per client request, attributed to the attempt it names.
	PostIssueMessage(ctx context.Context, objectiveID, to, body, idempotencyKey string, binding collmodel.MessageBinding) (collmodel.Message, error)
	ListMessages(ctx context.Context, objectiveID string, after int64, limit int) ([]collmodel.Message, error)
	ListReviews(ctx context.Context, objectiveID string) ([]collmodel.Review, error)
	// HandOff, UnreadMessages and MarkFetched let the runtime do and supply what
	// it already holds instead of the agent calling for it; see core.
	HandOff(ctx context.Context, in collaboration.HandoffInput) error
	UnreadMessages(ctx context.Context, participantID string, maxBytes int) (collmodel.MessagePage, error)
	MarkFetched(ctx context.Context, participantID string, seq int64) error
}

// Records is the durable state of executions and of the delivery of the
// Director messages they carry.
type Records interface {
	store.Executions
	SaveMessageDeliveries(context.Context, []collmodel.MessageDelivery) error
}

// HarnessResolver returns the authenticated executable and a catalog-validated
// model override. An empty resolved model delegates to the harness default.
type HarnessResolver func(ctx context.Context, harness, model string) (agent.Binary, string, error)

// Config wires a Service.
type Config struct {
	Turns       Turns
	Runtime     Runtime
	Mailbox     Mailbox
	Board       BoardStore
	Durable     Records
	Events      *store.EventWriter
	Agents      *team.Registry
	Context     *runtime.ContextBuilder
	Knowledge   runtime.KnowledgeLoader
	Harness     HarnessResolver
	EvidenceDir string
	// Heartbeat is how often a running turn checkpoints its progress. Zero
	// selects the default.
	Heartbeat    time.Duration
	ProbeTimeout time.Duration
	// Notify reports that an issue's view changed. It must not block.
	Notify          func(issueID string)
	Log             logr.Logger
	MaxReviewRounds int
	// Limits bound every native turn. Zero fields select DefaultTurnLimits.
	Limits TurnLimits
	// Tracer receives execution telemetry. Nil disables tracing.
	Tracer *tracing.Recorder
	// Settings reads the Director's budget for the trace's historical snapshot.
	Settings func(context.Context) (configuration.DesktopSettings, error)
	// Deliveries plans and runs the delivery of an accepted attempt. Nil keeps
	// acceptance without delivery: the issue is Done as soon as it is accepted.
	Deliveries Deliveries
	// RolePreferences returns the owner's explicit skill exclusions for a role
	// and harness ("CLAUDE" or "CODEX"), the signature of the Environment
	// Doctor's role preferences (PR #152). Nil inherits every native default.
	RolePreferences runtime.RolePreferences
}

// Service owns every issue execution. It is safe for concurrent use; each
// execution has its own worktrees, objective, sessions and worker.
type Service struct {
	turns          Turns
	runtime        Runtime
	mailbox        Mailbox
	board          BoardStore
	durable        Records
	events         *store.EventWriter
	agents         *team.Registry
	contextBuilder *runtime.ContextBuilder
	knowledge      runtime.KnowledgeLoader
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

	// worktreeMu serializes worktree creation: concurrent "git worktree add"
	// calls on one repository can fail on Git's own locks.
	worktreeMu sync.Mutex

	mu         sync.Mutex
	executions map[string]*execution
	// quarantined holds what is shown for executions set aside at startup, by
	// issue. It does not change after New returns.
	quarantined map[string]Execution
	closing     bool

	// changedMu guards changedObjectives. ObjectiveChanged runs on the
	// goroutine that committed a message, which may already hold s.mu, so it
	// only records the objective and wakes refreshObjectives.
	changedMu         sync.Mutex
	changedObjectives map[string]struct{}
	objectiveSignal   chan struct{}
}

type participant struct {
	profile teammodel.Profile // configured Team profile captured for this execution
	// model is the preflight-resolved model override; empty delegates to the
	// harness default.
	model string
	duty  runtimemodel.Duty
	id    string // collaboration participant id
	// searchPath is where the participant's harness finds tools, as this run's
	// preflight resolved it. It is not stored: every run resolves it again.
	searchPath string
}

// execution is one issue's state. Service.mu guards every field except the
// checkouts and the participants' ids, which the single worker writes during
// preparation before prepared is set.
type execution struct {
	uid        string
	version    int64
	persistErr error
	// unsaved is set by everything that changes durable state while a turn runs
	// and does not save it at once: native events, recordLocked and
	// changedLocked. The heartbeat saves such a change; every other step saves
	// its own, and the end of a turn always saves.
	unsaved bool
	// restartRounds asks the next run to restart the round budget after it
	// holds its workspace. Guarded by Service.mu; not persisted.
	restartRounds bool
	commentsSeen  map[string]bool
	receipts      map[string]commentReceipt // result of each Director request, by request ID
	leases        []*os.File
	view          Execution
	request       StartRequest
	assignee      participant
	reviewer      participant
	// checkouts are the issue's worktrees, one per repository. Both participants
	// work in them, one turn at a time.
	checkouts []workspace.Checkout

	prepared         bool
	submitted        bool              // the assignee handed off the captured snapshot
	verdict          collmodel.Verdict // reviewer's verdict on that snapshot
	trees            []string          // captured tree per repository
	pending          map[runtimemodel.Duty][]pendingMessage
	queued           []queuedComment // Director comments written before the objective existed
	projectSnapshot  *projectmodel.Project
	contextSnapshots map[runtimemodel.Duty]runtime.ExecutionContextPreview
	snapshotsUnsaved bool                           // contextSnapshots changed since the last checkpoint; guarded by Service.mu
	requestID        string                         // the Director action that began this attempt
	requests         map[string]bool                // every accepted action; true for a fresh start
	history          []string                       // objectives abandoned by fresh starts
	budgetDecisions  map[string]bool                // attempt/decision pairs already recorded
	lastBudget       *configuration.DesktopSettings // the last budget settings this execution read successfully
	lastReviewed     []string                       // snapshot commits the reviewer last reviewed in this execution
	rejection        *rejection                     // the reviewer's latest request for changes in this attempt
	summarized       string                         // the outcome whose execution summary is recorded
	priorRuns        int                            // runs recorded before the current worktrees

	// Tracing state, owned by the single worker of this attempt.
	trace   *tracing.Attempt
	runSpan *tracing.Span
	span    *tracing.Span // parent for the step in progress
	turnSeq int

	running bool
	run     int // identifies the current worker
	cancel  context.CancelFunc
}

// New returns a Service whose workers live within ctx.
func New(ctx context.Context, cfg Config) (*Service, error) {
	if cfg.Turns == nil || cfg.Runtime == nil || cfg.Mailbox == nil || cfg.Board == nil || cfg.Durable == nil || cfg.Events == nil || cfg.Agents == nil || cfg.Knowledge == nil || cfg.Harness == nil {
		return nil, errors.New("issue service requires turns, runtime, mailbox, agents, knowledge and harness")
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
	contextBuilder := cfg.Context
	if contextBuilder == nil {
		contextBuilder = runtime.NewContextBuilder(nil)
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
		contextBuilder: contextBuilder,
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
		quarantined:    map[string]Execution{},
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

// Close interrupts every execution and waits for its worker.
func (s *Service) Close(ctx context.Context) error {
	s.mu.Lock()
	s.closing = true
	for _, e := range s.executions {
		if e.running {
			e.setCauseLocked(CauseShutdown)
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

// closeDoneLocked publishes worker completion after shutdown has begun.
// s.mu must be held.
func (s *Service) closeDoneLocked() {
	if s.closing && s.workers == 0 && !s.doneClosed {
		close(s.done)
		s.doneClosed = true
	}
}
