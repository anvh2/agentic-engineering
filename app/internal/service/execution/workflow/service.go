package issues

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-logr/logr"
	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	collaboration "github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/service/project"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	working "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// PreviewExecutionContext composes the read-only execution context for an agent
// and optional globally-selected project using the same ContextBuilder that
// runtime execution uses. It never creates an execution or launches an agent.
func (s *Service) PreviewExecutionContext(ctx context.Context, agentID, projectID string) (ExecutionContextPreview, error) {
	if strings.TrimSpace(agentID) == "" {
		return ExecutionContextPreview{}, ErrInvalidRequest
	}
	agents, err := s.agents.List(ctx)
	if err != nil {
		return ExecutionContextPreview{}, err
	}
	var profile teammodel.Profile
	var found bool
	for _, a := range agents {
		if a.ID == agentID {
			profile = a
			found = true
			break
		}
	}
	if !found {
		return ExecutionContextPreview{}, ErrNotFound
	}
	var projectPtr *projectmodel.Project
	var repoDirs []string
	if strings.TrimSpace(projectID) != "" {
		p, err := s.board.WorkingProject(ctx, projectID)
		if err != nil {
			if errors.Is(err, store.ErrMissing) {
				projectPtr = nil
			} else {
				return ExecutionContextPreview{}, s.boardError(err)
			}
		} else {
			projectPtr = &p
			for _, r := range p.Repositories {
				if r.Path != "" {
					repoDirs = append(repoDirs, r.Path)
				}
			}
		}
	}
	builder := s.contextBuilder
	if builder == nil {
		builder = NewContextBuilder(nil)
	}
	preview, err := builder.BuildExecutionContext(ctx, ExecutionContextSource{
		Profile:        profile,
		Project:        projectPtr,
		RepositoryDirs: repoDirs,
	})
	if err != nil {
		return ExecutionContextPreview{}, err
	}
	if preview.knowledgeProblem != nil {
		s.log.WithName("Service.PreviewExecutionContext").Error(preview.knowledgeProblem, "BuildKnowledgeContext", "agent_id", agentID)
	}
	return preview, nil
}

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

// Store is the part of the collaboration store this service uses.
type Store interface {
	CreateObjective(ctx context.Context, in execruntime.ObjectiveInput) (execruntime.ObjectiveRecord, error)
	// PostIssueMessage writes a Director message of the issue conversation, once
	// per client request, attributed to the attempt it names.
	PostIssueMessage(ctx context.Context, objectiveID, to, body, idempotencyKey string, binding collmodel.MessageBinding) (collmodel.Message, error)
	ListMessages(ctx context.Context, objectiveID string, after int64, limit int) ([]collmodel.Message, error)
	ListReviews(ctx context.Context, objectiveID string) ([]collmodel.Review, error)
	ListTurns(ctx context.Context, objectiveID string, limit int) ([]coordination.TurnSummary, error)
	ObjectiveSpend(ctx context.Context, objectiveID string) (observability.SpendTotals, error)
	ResumesSession(ctx context.Context, participantID string, launch execruntime.SessionLaunch) (bool, error)
	// RecordLostTurnUsage stores the usage of an interrupted turn read from the
	// harness's record; see runtime.Service.RecordLostTurnUsage.
	RecordLostTurnUsage(ctx context.Context, turnID string, report []agent.Usage) error
	// HandOff, UnreadMessages and MarkFetched let the runtime do and supply what
	// it already holds instead of the agent calling for it; see core.
	HandOff(ctx context.Context, in collaboration.HandoffInput) error
	UnreadMessages(ctx context.Context, participantID string, maxBytes int) (collmodel.MessagePage, error)
	MarkFetched(ctx context.Context, participantID string, seq int64) error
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

// Knowledge is the engineering knowledge selected for one agent.
type Knowledge struct {
	Version   string
	Status    string
	Revision  string
	Bootstrap string
	Index     string
	Loaded    []string // selected for this turn
	Available []string // on-demand files materialized for this turn
	Directory string   // on-demand documents; valid until Release
	Release   func() error
}

// KnowledgeLoader loads an agent's knowledge for the given repositories.
type KnowledgeLoader func(ctx context.Context, profile teammodel.Profile, repositoryDirs []string) (Knowledge, error)

// HarnessResolver returns the authenticated executable and a catalog-validated
// model override. An empty resolved model delegates to the harness default.
type HarnessResolver func(ctx context.Context, harness, model string) (agent.Binary, string, error)

// Config wires a Service.
type Config struct {
	Turns       Turns
	Store       Store
	Board       BoardStore
	Durable     store.Executions
	Events      *store.EventWriter
	Agents      *team.Registry
	Context     *ContextBuilder
	Knowledge   KnowledgeLoader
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
	RolePreferences RolePreferences
}

// RolePreferences reads explicit owner overrides; it never discovers or stores
// them (see agent.LaunchPreferences).
type RolePreferences func(ctx context.Context, role, harness string) ([]string, error)

// Service owns every issue execution. It is safe for concurrent use; each
// execution has its own worktrees, objective, sessions and worker.
type Service struct {
	turns          Turns
	store          Store
	board          BoardStore
	durable        store.Executions
	events         *store.EventWriter
	agents         *team.Registry
	contextBuilder *ContextBuilder
	knowledge      KnowledgeLoader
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
	preferences    RolePreferences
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
	duty  coordination.Duty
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
	pending          map[coordination.Duty][]pendingMessage
	queued           []queuedComment // Director comments written before the objective existed
	projectSnapshot  *projectmodel.Project
	contextSnapshots map[coordination.Duty]ExecutionContextPreview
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
	if cfg.Turns == nil || cfg.Store == nil || cfg.Board == nil || cfg.Durable == nil || cfg.Events == nil || cfg.Agents == nil || cfg.Knowledge == nil || cfg.Harness == nil {
		return nil, errors.New("issue service requires turns, store, agents, knowledge and harness")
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
		contextBuilder = NewContextBuilder(nil)
	}
	s := &Service{
		tracer:         cfg.Tracer,
		settings:       cfg.Settings,
		preferences:    cfg.RolePreferences,
		deliveries:     cfg.Deliveries,
		turns:          cfg.Turns,
		store:          cfg.Store,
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

// Start begins executing an issue, or resumes one that failed or was stopped.
// Exactly one execution of an issue can be active: concurrent calls get
// ErrAlreadyRunning.
func (s *Service) Start(ctx context.Context, req StartRequest) (Execution, error) {
	if len(req.RequestID) > maxRequestIDBytes {
		return Execution{}, fmt.Errorf("%w: request ID is too long", ErrInvalidRequest)
	}
	if err := s.readable(req.IssueID); err != nil {
		return Execution{}, err
	}
	// A repeated action is answered before the board checks: the first call may
	// already have moved the issue on.
	s.mu.Lock()
	original, repeated, err := s.repeatedStartLocked(req)
	s.mu.Unlock()
	if err != nil || repeated {
		return original, err
	}
	issue, err := s.board.WorkingIssue(ctx, req.IssueID)
	if err != nil {
		return Execution{}, s.boardError(err)
	}
	if issue.Status != working.Todo && issue.Status != working.InProgress {
		return Execution{}, ErrInvalidRequest
	}
	req.IssueKey, req.ProjectID, req.Title = issue.IssueKey, issue.Project, issue.Title
	req.Description = issue.Description
	req.WorkspacePolicy, req.CommitPolicy = issue.WorkspacePolicy, issue.CommitPolicy
	req.AssigneeID, req.ReviewerID = issue.Assignee, issue.Reviewer
	assignee, reviewer, err := s.assignment(ctx, req)
	if err != nil {
		return Execution{}, err
	}
	project, err := s.board.WorkingProject(ctx, issue.Project)
	if err != nil {
		return Execution{}, s.boardError(err)
	}
	req.ProjectName = project.Name
	req.Repositories = nil
	for _, r := range project.Repositories {
		repo := workspace.Repository{ID: r.ID, Name: r.Name, Path: r.Path}
		if r.ID == project.DefaultRepository {
			req.Repositories = append([]workspace.Repository{repo}, req.Repositories...)
		} else {
			req.Repositories = append(req.Repositories, repo)
		}
	}
	repositories, err := s.resolveRepositories(ctx, req.Repositories)
	if err != nil {
		return Execution{}, err
	}
	req.Repositories = repositories
	req.Comments = slices.Clone(req.Comments)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return Execution{}, errors.New("application is shutting down")
	}
	if original, repeated, err := s.repeatedStartLocked(req); err != nil || repeated {
		return original, err
	}
	latest, err := s.board.WorkingIssue(ctx, req.IssueID)
	if err != nil {
		return Execution{}, s.boardError(err)
	}
	if latest.Revision != issue.Revision {
		return Execution{}, erp.Conflict
	}
	previous := s.executions[req.IssueID]
	if previous != nil && previous.running {
		return Execution{}, ErrAlreadyRunning
	}
	if previous != nil && previous.view.Phase == PhaseInReview {
		return Execution{}, ErrAwaitingDirector
	}
	requestedFresh := req.Fresh
	var e *execution
	if previous != nil && previous.view.Phase == PhaseAccepted {
		// A reopened issue starts a new objective, never resumes accepted sessions.
		req.Fresh = true
	}
	if previous != nil && req.Fresh {
		if e, err = s.freshExecution(previous, req, assignee, reviewer, project, latest); err != nil {
			return Execution{}, err
		}
	} else if previous != nil {
		if err := previous.retryError(req, assignee, reviewer); err != nil {
			return Execution{}, err
		}
		e = cloneAttempt(previous)
		e.view.Attempt++
		e.view.Error = ""
		// A repeated rejection is judged within one attempt: the Director's
		// decision between attempts is new input, not a stale rejection.
		e.rejection = nil
		resumed := previous.view.Cause == CauseEscalation
		if used := e.view.ReviewRounds; used > 0 && resumed {
			// An escalation does not count as an attempt, so it does not get
			// a new round budget either: the rounds already used still count.
			s.recordLocked(e, "lifecycle", "Runtime", fmt.Sprintf("Review rounds continue for attempt %d (%d used)", e.view.Attempt, used))
		} else if used > 0 {
			// Rounds are budgeted per attempt. Earlier reviews stay in the
			// execution history; only the counter that ends an attempt restarts.
			e.view.ReviewRounds = 0
			s.recordLocked(e, "lifecycle", "Runtime", fmt.Sprintf("Review rounds restarted for attempt %d (%d used before)", e.view.Attempt, used))
		}
		if !e.prepared {
			// No native turn depends on the earlier setup, so a retry applies
			// the configuration the Director has now.
			e.reconfigure(req, assignee, reviewer, project)
		} else {
			e.useModels(assignee.Model, reviewer.Model)
		}
		if resumed {
			s.recordLocked(e, "lifecycle", "Director", fmt.Sprintf("Escalation resumed with the Director's decision (attempt %d)", e.view.Attempt))
		} else {
			s.recordLocked(e, "lifecycle", "Director", fmt.Sprintf("Retry requested (attempt %d)", e.view.Attempt))
		}
	} else {
		uid, err := uuid.NewRandom()
		if err != nil {
			return Execution{}, fmt.Errorf("create execution identity: %w", err)
		}
		e = s.newExecution(req, assignee, reviewer, 1)
		e.uid = uid.String()
		projCopy := project
		e.projectSnapshot = &projCopy
		e.queueBoardComments(latest)
		s.recordLocked(e, "lifecycle", "Director", "Execution started (attempt 1)")
	}
	e.requestID = req.RequestID
	if req.RequestID != "" {
		e.requests[req.RequestID] = requestedFresh
	}
	// The replacement is made durable before anything is abandoned: a checkpoint
	// that cannot be written fails the request with the previous execution
	// untouched and still retryable on its own objective and sessions.
	if err := s.admitLocked(e, PhasePreparing); err != nil {
		return Execution{}, err
	}
	if previous != nil && req.Fresh {
		if err := s.abandonLocked(ctx, previous, e); err != nil {
			return Execution{}, err
		}
	}
	s.startWorkerLocked(e)
	s.executions[req.IssueID] = e
	return s.cloneLocked(e), nil
}

// abandonLocked closes the logical sessions of the execution a fresh start
// replaces, before the replacement is admitted to run. The replacement is
// already durable. A failed settlement restores the previous checkpoint, so the
// previous execution stays retryable; once the objective is settled the
// abandonment cannot be undone, so the cleanup after it only reports. s.mu must
// be held.
func (s *Service) abandonLocked(ctx context.Context, previous, replacement *execution) error {
	if err := s.settleObjectives(context.WithoutCancel(ctx), replacement.history...); err != nil {
		// The replacement row replaced the previous one at the replacement's version.
		previous.version = replacement.version
		if restoreErr := s.persistLocked(previous); restoreErr != nil {
			s.log.Error(restoreErr, "restore the checkpoint of an execution whose fresh start failed", "issue_id", previous.view.IssueID)
		}
		return fmt.Errorf("settle abandoned objective: %w", err)
	}
	if err := s.releaseKnowledgeGeneration(previous, previous.firstAttempt()); err != nil {
		// Housekeeping of files only; the next knowledge cleanup removes what is left.
		s.log.Error(err, "release abandoned knowledge", "issue_id", previous.view.IssueID)
	}
	return nil
}

// settleObjectives closes the sessions of generations whose execution is over,
// so no turn resumes them. A resumable execution (stopped, failed,
// interrupted or waiting for the Director) is never settled: a retry or a
// Director comment continues its native sessions. A failure is logged and left
// to the next recovery, which settles again; settling is idempotent.
func (s *Service) settleObjectives(ctx context.Context, objectiveIDs ...string) error {
	for _, id := range objectiveIDs {
		if id == "" {
			continue
		}
		if err := s.store.SettleObjective(ctx, id); err != nil {
			s.log.Error(err, "settle objective", "objective_id", id)
			return err
		}
	}
	return nil
}

// repeatedStartLocked reports whether req repeats an accepted Director action.
// The same ID for another issue or intent is rejected. s.mu must be held.
func (s *Service) repeatedStartLocked(req StartRequest) (Execution, bool, error) {
	if req.RequestID == "" {
		return Execution{}, false, nil
	}
	for issueID, e := range s.executions {
		fresh, seen := e.requests[req.RequestID]
		if !seen {
			continue
		}
		if issueID != req.IssueID || fresh != req.Fresh {
			return Execution{}, false, erp.Conflict
		}
		return s.cloneLocked(e), true, nil
	}
	return Execution{}, false, nil
}

// freshExecution replaces a failed, stopped or interrupted execution with new
// worktrees, a new objective and new native sessions. The earlier worktrees,
// runs, usage and evidence stay. s.mu must be held.
func (s *Service) freshExecution(previous *execution, req StartRequest,
	assignee, reviewer teammodel.Profile, project projectmodel.Project, issue working.Issue) (*execution, error) {
	if !previous.retryable() && !(previous.view.Phase == PhaseAccepted && issue.Status == working.Todo && !previous.view.SettlementPending) {
		return nil, ErrAlreadyRunning
	}
	// A surviving native process still holds the lease of its worktree; it
	// must exit before a second writer starts anywhere.
	if err := verifyIdle(previous); err != nil {
		return nil, err
	}
	e := s.newExecution(req, assignee, reviewer, previous.view.Attempt+1)
	e.uid, e.version = previous.uid, previous.version
	e.view.FirstAttempt = e.view.Attempt
	e.view.Runs = slices.Clone(previous.view.Runs)
	e.view.Commands = slices.Clone(previous.view.Commands)
	e.view.Activity = slices.Clone(previous.view.Activity)
	e.view.EscalatedAttempts = slices.Clone(previous.view.EscalatedAttempts)
	e.priorRuns = len(e.view.Runs)
	e.history = slices.Clone(previous.history)
	if previous.view.ObjectiveID != "" {
		e.history = append(e.history, previous.view.ObjectiveID)
	}
	e.receipts = maps.Clone(previous.receipts)
	if e.receipts == nil {
		e.receipts = map[string]commentReceipt{}
	}
	e.requests = maps.Clone(previous.requests)
	if e.requests == nil {
		e.requests = map[string]bool{}
	}
	e.projectSnapshot = &project
	e.snapshotsUnsaved = true // the earlier attempt's context does not carry over
	e.queueBoardComments(issue)
	for i := range e.queued {
		e.queued[i].Carried = true
	}
	s.recordLocked(e, "lifecycle", "Director", fmt.Sprintf("Fresh execution started (attempt %d)", e.view.Attempt))
	for _, checkout := range previous.checkouts {
		s.recordLocked(e, "lifecycle", "Runtime", "Kept the earlier worktree "+checkout.Dir)
	}
	return e, nil
}

func (e *execution) queueBoardComments(issue working.Issue) {
	for i, comment := range issue.Comments {
		id := comment.ID
		if id == "" {
			id = uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("%s:legacy:%d", issue.ID, i))).String()
		}
		e.queued = append(e.queued, queuedComment{ID: id, Body: comment.Body, Attempt: e.view.Attempt})
		e.commentsSeen[id] = true
	}
}

func (e *execution) retryable() bool {
	return e.view.Phase == PhaseFailed || e.view.Phase == PhaseStopped || e.view.Phase == PhaseInterrupted
}

// firstAttempt is the attempt that began the current worktrees. Checkpoints
// written before fresh starts existed record none.
func (e *execution) firstAttempt() int {
	return max(e.view.FirstAttempt, 1)
}

// Stop interrupts an active execution, or withdraws a result that waits for
// the Director. Stopping a stopped execution has no effect.
func (s *Service) Stop(issueID string) (Execution, error) {
	if err := s.readable(issueID); err != nil {
		return Execution{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.executions[issueID]
	if e == nil {
		return Execution{}, ErrNotFound
	}
	if e.view.Phase == PhaseAccepting || e.view.Phase == PhaseAccepted {
		return Execution{}, fmt.Errorf("%w: the Director's acceptance cannot be stopped", ErrInvalidRequest)
	}
	if e.running {
		if e.view.Phase == PhaseInReview {
			return Execution{}, ErrAlreadyRunning
		}
		if e.view.Phase != PhaseStopping {
			e.setCauseLocked(CauseOwnerStop)
			e.transition(PhaseStopping, "Interrupting the native turn")
			s.recordLocked(e, "lifecycle", "Director", "Stop requested")
			e.cancel()
			if err := s.persistLocked(e); err != nil {
				return Execution{}, err
			}
		}
		return s.cloneLocked(e), nil
	}
	if e.view.Phase == PhaseInReview || e.view.Phase == PhaseFailed || e.view.Phase == PhaseInterrupted {
		// A manually completed issue keeps its failed execution as it was. A
		// result still in review may be withdrawn, so that the issue can be
		// reopened without accepting it.
		issue, err := s.board.WorkingIssue(s.ctx, issueID)
		if err != nil && !errors.Is(err, store.ErrMissing) {
			return Execution{}, s.boardError(err)
		}
		if err == nil && issue.Status == working.Done && e.view.Phase != PhaseInReview {
			return Execution{}, fmt.Errorf("%w: reopen the issue before stopping its execution", ErrInvalidRequest)
		}
		// A stopped result needs a fresh independent verdict.
		e.transition(PhaseStopped, "Stopped by the Director")
		e.view.ApprovedReview = ""
		e.verdict = ""
		s.recordLocked(e, "lifecycle", "Director", "Stopped")
		if err := s.persistLocked(e); err != nil {
			return Execution{}, err
		}
	}
	return s.cloneLocked(e), nil
}

// Comment delivers a Director comment. Mentioned agents receive it in their
// next turn; on a result in review, a mention starts that turn immediately.
func (s *Service) Comment(ctx context.Context, issueID, requestID, body string) (CommentResult, error) {
	return s.comment(ctx, issueID, requestID, body, 0, nil)
}

// SendConversationMessage targets participants in the current execution attempt.
func (s *Service) SendConversationMessage(ctx context.Context, issueID, requestID, body string, attempt int, agentIDs []string) (CommentResult, error) {
	if attempt < 1 {
		return CommentResult{}, ErrInvalidRequest
	}
	return s.comment(ctx, issueID, requestID, body, attempt, agentIDs)
}

func (s *Service) comment(ctx context.Context, issueID, requestID, body string, attempt int, agentIDs []string) (CommentResult, error) {
	logger := s.log.WithName("Service.comment").WithValues("issue_id", issueID)
	if err := s.readable(issueID); err != nil {
		return CommentResult{}, err
	}
	body = strings.TrimSpace(body)
	if body == "" || len(body) > collaboration.MaxMessageBytes {
		return CommentResult{}, erp.Invalid(erp.CommentLengthInvalid)
	}
	if id, err := uuid.Parse(requestID); err != nil || id.String() != requestID {
		return CommentResult{}, erp.Invalid(erp.CommentRequestInvalid)
	}
	s.mu.Lock()
	issue, err := s.board.WorkingIssue(ctx, issueID)
	if err != nil {
		s.mu.Unlock()
		return CommentResult{}, s.boardError(err)
	}
	if issue.Status == working.Done {
		s.mu.Unlock()
		return CommentResult{}, erp.Invalid(erp.CommentNeedsReopen)
	}
	e := s.executions[issueID]
	digest := commentDigest(body, attempt, agentIDs)
	if e != nil && e.commentsSeen[requestID] {
		// A repeated request answers as the first one did, whatever the
		// execution has done since. The same ID for another message is refused.
		receipt, known := e.receipts[requestID]
		s.mu.Unlock()
		if !known {
			return CommentResult{Delivery: "recorded", Recipients: []string{}}, nil
		}
		if receipt.Digest != digest {
			return CommentResult{}, erp.Conflict
		}
		return CommentResult{Delivery: receipt.Delivery, Recipients: slices.Clone(receipt.Recipients)}, nil
	}
	var targets []participant
	if attempt > 0 {
		if e == nil || e.view.Attempt != attempt {
			s.mu.Unlock()
			return CommentResult{}, erp.Invalid(erp.CommentTargetInvalid)
		}
		targets = e.participantsByID(agentIDs)
		if len(targets) != len(agentIDs) {
			s.mu.Unlock()
			return CommentResult{}, erp.Invalid(erp.CommentTargetInvalid)
		}
	} else if e != nil {
		targets = e.mentioned(body)
	}
	if e != nil && (e.view.Phase == PhaseAccepting || e.view.Phase == PhaseAccepted) {
		s.mu.Unlock()
		return CommentResult{}, erp.Invalid(erp.CommentNotAccepted)
	}
	if _, err := s.board.AppendIssueComment(ctx, issueID, working.Comment{ID: requestID, Body: body}); err != nil {
		s.mu.Unlock()
		return CommentResult{}, s.boardError(err)
	}
	if e == nil {
		s.mu.Unlock()
		return CommentResult{Delivery: "recorded", Recipients: []string{}}, nil
	}
	result := CommentResult{Delivery: "recorded", Recipients: []string{}}
	for _, p := range targets {
		result.Recipients = append(result.Recipients, p.profile.Username)
	}
	if e.view.ObjectiveID == "" {
		e.queued = append(e.queued, queuedComment{ID: requestID, Body: body, AgentIDs: agentIDs, Typed: attempt > 0, Attempt: e.view.Attempt})
		result.Delivery = "on_retry"
		if e.running {
			result.Delivery = "queued"
		}
		e.commentsSeen[requestID] = true
		e.receipts[requestID] = commentReceipt{Digest: digest, Delivery: result.Delivery, Recipients: slices.Clone(result.Recipients)}
		s.recordLocked(e, "comment", "Director", body)
		err := s.persistLocked(e)
		if err != nil {
			e.queued = e.queued[:len(e.queued)-1]
			delete(e.commentsSeen, requestID)
			delete(e.receipts, requestID)
		}
		s.mu.Unlock()
		return result, err
	}
	// Keep execution identity stable through durable message insertion and
	// queue registration. Acceptance and fresh starts use the same lock.
	objectiveID := e.view.ObjectiveID
	defer s.mu.Unlock()

	to := ""
	if len(targets) == 1 {
		to = targets[0].profile.Username
	}
	// The message is created once and attributed at creation: a repeated
	// request finds the original, whichever objective holds it.
	message, err := s.store.PostIssueMessage(ctx, objectiveID, to, body, requestID,
		collmodel.MessageBinding{IssueUID: issueID, Attempt: e.view.Attempt})
	if err != nil {
		logger.Error(err, "Store.PostIssueMessage")
		return CommentResult{}, fmt.Errorf("record comment: %w", err)
	}
	if err := s.queueDeliveries(ctx, message.Seq, targets); err != nil {
		logger.Error(err, "Durable.SaveMessageDeliveries")
		return CommentResult{}, fmt.Errorf("record delivery: %w", err)
	}

	e.commentsSeen[requestID] = true
	s.recordLocked(e, "comment", "Director", body)
	// The receipt is stored with the same checkpoint that records the outcome.
	remember := func() {
		e.receipts[requestID] = commentReceipt{Digest: digest, Delivery: result.Delivery, Recipients: slices.Clone(result.Recipients)}
	}
	if s.executions[issueID] != e || e.view.Phase == PhaseAccepting || e.view.Phase == PhaseAccepted || len(targets) == 0 {
		remember()
		return result, s.persistLocked(e)
	}
	for _, p := range targets {
		e.pending[p.duty] = append(e.pending[p.duty], pendingMessage{Seq: message.Seq, Body: body})
	}
	e.view.PendingComments = e.pendingCount()
	if e.running {
		result.Delivery = "queued"
		remember()
		return result, s.persistLocked(e)
	}
	if e.view.Phase == PhaseInReview && !s.closing {
		result.Delivery = "started"
		remember()
		// The Director's new input restarts the round budget once the
		// continuation holds its workspace; a continuation that never
		// starts must not erase the rounds already used.
		e.restartRounds = true
		return result, s.launchLocked(e, PhaseResponding)
	}
	result.Delivery = "on_retry"
	remember()
	return result, s.persistLocked(e)
}

// commentDigest identifies what a Director request asks for, so that a repeat
// is recognised and a different message under the same ID is not.
func commentDigest(body string, attempt int, agentIDs []string) string {
	ids := slices.Clone(agentIDs)
	slices.Sort(ids)
	sum := sha256.Sum256([]byte(body + "\x00" + strconv.Itoa(attempt) + "\x00" + strings.Join(slices.Compact(ids), "\x00")))
	return hex.EncodeToString(sum[:])
}

// Accept records the Director's acceptance of an independently approved
// result. It is refused while work is running, without a current approval, or
// when the implementation differs from what was approved.
func (s *Service) Accept(ctx context.Context, issueID, note string) (Execution, error) {
	if err := s.readable(issueID); err != nil {
		return Execution{}, err
	}
	note = strings.TrimSpace(note)
	if len(note) > collaboration.MaxSummaryBytes/2 {
		return Execution{}, erp.Invalid(erp.AcceptNoteTooLong)
	}
	s.mu.Lock()
	e := s.executions[issueID]
	if e == nil {
		s.mu.Unlock()
		return Execution{}, ErrNotFound
	}
	// A repeated Accept of an accepted issue returns the first result and
	// changes nothing (DB-05): no second delivery check, activity entry or note.
	if !e.running && e.view.Phase == PhaseAccepted {
		if e.view.SettlementPending {
			if err := s.reconcileSettlement(context.WithoutCancel(ctx), e); err != nil {
				view := s.cloneLocked(e)
				s.mu.Unlock()
				return view, erp.IssueSettlementPending
			}
			e.view.SettlementPending = false
			if err := s.persistLocked(e); err != nil {
				s.mu.Unlock()
				return Execution{}, err
			}
		}
		view := s.cloneLocked(e)
		s.mu.Unlock()
		return view, nil
	}
	if e.running || e.view.Phase != PhaseInReview || e.verdict != collmodel.VerdictApproved || e.pendingCount() > 0 || s.closing {
		s.mu.Unlock()
		return Execution{}, ErrNotInReview
	}
	e.running = true
	e.transition(PhaseAccepting, "Verifying the approved change")
	e.view.AcceptNote = note
	if err := s.persistLocked(e); err != nil {
		e.running = false
		s.mu.Unlock()
		return Execution{}, err
	}
	s.workers++
	s.mu.Unlock()

	defer s.finishWorker()
	// Acceptance is caller-scoped and also stops on application shutdown.
	acceptCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer cancel()
	defer stop()
	err := s.accept(acceptCtx, e, note)

	s.mu.Lock()
	defer s.mu.Unlock()
	e.running = false
	if errors.Is(err, ErrStale) {
		e.transition(PhaseFailed, "Acceptance refused")
		e.view.Error, e.view.ApprovedReview = ErrStale.Error(), ""
		e.submitted, e.verdict = false, ""
		s.recordLocked(e, "lifecycle", "Runtime", "Acceptance refused: "+err.Error())
		return s.cloneLocked(e), errors.Join(err, s.persistLocked(e))
	}
	if err != nil {
		e.transition(PhaseInReview, "Waiting for the Director")
		return s.cloneLocked(e), errors.Join(err, s.persistLocked(e))
	}
	e.transition(PhaseAccepted, "Accepted by the Director")
	e.view.AcceptedAt, e.view.AcceptNote = now(), note
	s.traceAccepted(e)
	s.recordLocked(e, "lifecycle", "Director", "Accepted the reviewed change")
	err = s.persistLocked(e)
	if err != nil {
		return s.cloneLocked(e), err
	}
	if e.view.SettlementPending {
		return s.cloneLocked(e), erp.IssueSettlementPending
	}
	return s.cloneLocked(e), nil
}

func (s *Service) accept(ctx context.Context, e *execution, note string) (resultErr error) {
	leases, err := leaseWorkspaces(ctx, e)
	if err != nil {
		return err
	}
	defer func() {
		if err := closeLeases(leases); err != nil && resultErr == nil {
			resultErr = fmt.Errorf("release workspace lease: %w", err)
		}
	}()
	s.mu.Lock()
	objectiveID, approved := e.view.ObjectiveID, e.view.ApprovedReview
	trees := slices.Clone(e.trees)
	s.mu.Unlock()

	reviews, err := s.store.ListReviews(ctx, objectiveID)
	if err != nil {
		return err
	}
	if len(reviews) == 0 || reviews[len(reviews)-1].ID != approved || reviews[len(reviews)-1].Verdict != collmodel.VerdictApproved {
		return ErrNotInReview
	}
	if err := s.verifyUnchanged(ctx, e, trees); err != nil {
		return err
	}
	deliveries := s.assessDelivery(ctx, e)
	// One transaction records the acceptance and settles the objective, closing
	// its sessions: nothing resumes them again.
	if err := s.store.AcceptObjective(ctx, objectiveID, approved); err != nil {
		return err
	}
	if err := s.settleAccepted(e); err != nil {
		s.mu.Lock()
		e.view.SettlementPending = true
		s.recordLocked(e, "lifecycle", "Runtime", "Acceptance recorded; knowledge cleanup needs reconciliation")
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e.recordDelivery(deliveries)
	return nil
}

// settleAccepted is retry-safe. The acceptance and the settled objective are
// already durable; a failed cleanup is exposed and retried by Accept or
// recovery.
func (s *Service) settleAccepted(e *execution) error {
	return s.releaseKnowledgeGeneration(e, e.firstAttempt())
}

func (s *Service) reconcileSettlement(ctx context.Context, e *execution) error {
	if err := s.settleObjectives(ctx, e.history...); err != nil {
		return err
	}
	if err := s.releaseHistoricalKnowledge(e); err != nil {
		return err
	}
	if e.view.Phase == PhaseAccepted {
		// Acceptance settles its objective in the same transaction; an objective
		// an earlier version left open is settled here. Settling is idempotent.
		status, err := s.store.ObjectiveStatus(ctx, e.view.ObjectiveID)
		if err != nil {
			return err
		}
		if status != execruntime.ObjectiveDone {
			if err := s.store.SettleAccepted(ctx, e.view.ObjectiveID); err != nil {
				s.log.Error(err, "settle accepted objective", "objective_id", e.view.ObjectiveID)
				return err
			}
		}
		return s.settleAccepted(e)
	}
	return nil
}

// Get returns the issue's full view. An issue never executed in this app
// session has an empty view with no phase.
func (s *Service) Get(ctx context.Context, issueID string) (Execution, error) {
	if view, aside := s.quarantined[issueID]; aside {
		return view, nil
	}
	s.mu.Lock()
	e := s.executions[issueID]
	if e == nil {
		s.mu.Unlock()
		return Execution{}, nil
	}
	view := s.cloneLocked(e)
	history := slices.Clone(e.history)
	s.mu.Unlock()
	for i := range view.Repositories {
		s.restorePatchPreview(&view.Repositories[i])
	}
	return s.hydrate(ctx, view, history, true)
}

// List returns every execution with runs and usage but without patches,
// commands, activity or messages.
func (s *Service) List(ctx context.Context) ([]Execution, error) {
	s.mu.Lock()
	views := make([]Execution, 0, len(s.executions))
	histories := make(map[string][]string, len(s.executions))
	for issueID, e := range s.executions {
		histories[issueID] = slices.Clone(e.history)
		view := s.cloneLocked(e)
		view.Activity, view.Commands = []Activity{}, []Command{}
		for i := range view.Repositories {
			view.Repositories[i].Patch = ""
		}
		views = append(views, view)
	}
	s.mu.Unlock()
	for _, view := range s.quarantined {
		views = append(views, view)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].IssueKey < views[j].IssueKey })
	for i := range views {
		if views[i].Phase == PhaseQuarantined {
			continue // there is nothing readable to add
		}
		full, err := s.hydrate(ctx, views[i], histories[views[i].IssueID], false)
		if err != nil {
			return nil, err
		}
		full.Messages = []Message{}
		views[i] = full
	}
	return views, nil
}

// ObjectiveChanged notifies the view of the issue that owns an objective. It is
// the collaboration runtime's message observer, which runs after a message
// commits and may run on a goroutine that holds s.mu (a Director comment
// inserts its message under s.mu). It therefore never takes s.mu and never
// blocks: the view is refreshed by refreshObjectives. Durable state is
// unaffected; only the "changed" signal to the desktop is deferred.
func (s *Service) ObjectiveChanged(objectiveID string) {
	s.changedMu.Lock()
	s.changedObjectives[objectiveID] = struct{}{}
	s.changedMu.Unlock()
	select {
	case s.objectiveSignal <- struct{}{}:
	default:
	}
}

// refreshObjectives stamps and announces the views whose objectives received
// messages. Signals are coalesced: every objective recorded before a wake is
// refreshed by it. It runs until the service closes.
func (s *Service) refreshObjectives() {
	defer s.finishWorker()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.objectiveSignal:
		}
		s.changedMu.Lock()
		changed := s.changedObjectives
		s.changedObjectives = map[string]struct{}{}
		s.changedMu.Unlock()
		s.mu.Lock()
		for _, e := range s.executions {
			if _, ok := changed[e.view.ObjectiveID]; ok && e.view.ObjectiveID != "" {
				s.changedLocked(e)
			}
		}
		s.mu.Unlock()
	}
}

// hydrate adds the durable collaboration records to a view. Runs and usage of
// objectives abandoned by fresh starts are included. The Working view retains
// only current objective messages, tasks and reviews; the conversation across
// objectives is read on demand with Conversation, never embedded here. A
// listing skips messages: it does not show them.
func (s *Service) hydrate(ctx context.Context, view Execution, history []string, withMessages bool) (Execution, error) {
	var earlier []coordination.TurnSummary
	for _, objectiveID := range history {
		turns, err := s.store.ListTurns(ctx, objectiveID, collaboration.MaxReadLimit)
		if err != nil {
			return view, err
		}
		earlier = append(earlier, turns...)
	}
	if view.ObjectiveID == "" {
		applyTurns(&view, earlier)
		applyScope(&view)
		return view, nil
	}
	var err error
	if withMessages {
		messages, err := s.store.ListMessages(ctx, view.ObjectiveID, 0, 0)
		if err != nil {
			return view, err
		}
		for _, m := range messages {
			view.Messages = append(view.Messages, Message{
				Seq:  m.Seq,
				From: m.From,
				To:   m.To,
				Body: m.Body,
				At:   m.CreatedAt.Format(time.RFC3339Nano),
			})
		}
	}
	if view.Reviews, err = s.store.ListReviews(ctx, view.ObjectiveID); err != nil {

		return view, err
	}
	turns, err := s.store.ListTurns(ctx, view.ObjectiveID, collaboration.MaxReadLimit)
	if err != nil {
		return view, err
	}
	applyTurns(&view, append(earlier, turns...))
	applyScope(&view)
	return view, nil
}

// conversationMessage converts a durable conversation message to its view.
func conversationMessage(m collmodel.ConversationMessage) Message {
	out := Message{
		Attempt: m.Attempt, Seq: m.Seq, From: m.From, To: m.To, Body: m.Body, At: m.At.Format(time.RFC3339Nano),
		RequestID: m.RequestID, FromName: m.FromName, FromHarness: m.FromHarness, FromDuty: m.FromDuty,
	}
	for _, d := range m.Deliveries {
		out.Deliveries = append(out.Deliveries, MessageDelivery{Recipient: d.Recipient, Status: d.Status, Error: d.Error})
	}
	return out
}

// applyTurns completes the view's runs from their durable turn records.
func applyTurns(view *Execution, turns []coordination.TurnSummary) {
	byTurn := make(map[string]coordination.TurnSummary, len(turns))
	usage := make(map[string][]Usage, len(turns))
	for _, turn := range turns {
		byTurn[turn.TurnID] = turn
		for _, u := range turn.Usage {
			usage[turn.TurnID] = append(usage[turn.TurnID], usageView(u))
		}
	}
	known := make(map[string]bool, len(view.Runs))
	for _, run := range view.Runs {
		known[run.TurnID] = true
	}
	for _, turn := range turns {
		if known[turn.TurnID] {
			continue
		}
		assigned := view.Assignee
		if assigned.ID != turn.AgentID {
			assigned = view.Reviewer
		}
		run := Run{
			TurnID:       turn.TurnID,
			Attempt:      view.Attempt,
			Duty:         assigned.Duty,
			AgentID:      turn.AgentID,
			AgentName:    turn.Name,
			Harness:      assigned.Harness,
			Purpose:      "Recovered run",
			StartedAt:    turn.StartedAt.Format(time.RFC3339Nano),
			FinalText:    turn.FinalText,
			ToolFailures: turn.ToolFailures,
		}
		view.Runs = append(view.Runs, run)
	}
	for i := range view.Runs {
		run := &view.Runs[i]
		if record, ok := byTurn[run.TurnID]; ok {
			run.State, run.NativeSessionID = record.State, record.NativeSessionID
			run.EvidencePath, run.EvidenceSHA256 = record.LogPath, record.LogSHA256
			if record.EndedAt != nil {
				run.EndedAt = record.EndedAt.Format(time.RFC3339Nano)
			}
		}
		if records := usage[run.TurnID]; records != nil {
			run.Usage = records
		}
	}
}

func usageView(u observability.TurnUsageSummary) Usage {
	out := Usage{
		Model:         u.Model,
		UncachedInput: u.UncachedInput,
		Reasoning:     u.Reasoning,
		CostKind:      u.CostKind,
		CacheRead:     u.CacheRead,
		CacheWrite:    u.CacheWrite,
		Output:        u.Output,
		CostUSD:       u.CostUSD,
		PeakContext:   u.PeakContext,
		Partial:       u.Coverage == observability.UsageCoveragePartial,
	}
	if u.UncachedInput == nil || u.CacheRead == nil || (u.Provider != string(agent.Codex) && u.CacheWrite == nil) {
		return out
	}
	total := *u.UncachedInput
	if u.CacheRead != nil {
		total += *u.CacheRead
	}
	if u.CacheWrite != nil {
		total += *u.CacheWrite
	}
	out.InputTokens = &total
	return out
}

func (s *Service) assignment(ctx context.Context, req StartRequest) (teammodel.Profile, teammodel.Profile, error) {
	var none teammodel.Profile
	invalid := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidRequest, fmt.Sprintf(format, a...))
	}
	if req.IssueID == "" || strings.TrimSpace(req.Title) == "" {
		return none, none, invalid("issue ID and title are required")
	}
	if len(req.Title)+len(req.Description) > collaboration.MaxMessageBytes*4 {
		return none, none, invalid("issue text is too long")
	}
	if len(req.Comments) > 50 {
		return none, none, invalid("too many comments to deliver at once")
	}
	if req.AssigneeID == "" || req.ReviewerID == "" || req.AssigneeID == req.ReviewerID {
		return none, none, erp.IssueAssignmentRequired
	}
	agents, err := s.agents.List(ctx)
	if err != nil {
		return none, none, err
	}
	find := func(id string) (teammodel.Profile, bool) {
		for _, profile := range agents {
			if profile.ID == id {
				return profile, true
			}
		}
		return none, false
	}
	assignee, ok := find(req.AssigneeID)
	if !ok {
		return none, none, erp.IssueAssignmentRequired
	}
	reviewer, ok := find(req.ReviewerID)
	if !ok {
		return none, none, erp.IssueAssignmentRequired
	}
	for _, p := range []*teammodel.Profile{&assignee, &reviewer} {
		if strings.TrimSpace(p.KnowledgeRoot) == "" && s.contextBuilder != nil && s.contextBuilder.store != nil {
			source, err := s.contextBuilder.store.KnowledgeSource(ctx)
			if err != nil {
				return none, none, err
			}
			p.KnowledgeRoot = source["root"]
		}
		if strings.TrimSpace(p.KnowledgeRoot) == "" {
			return none, none, erp.IssueKnowledgeRequired
		}
	}
	return assignee, reviewer, nil
}

func (s *Service) resolveRepositories(ctx context.Context, repositories []workspace.Repository) ([]workspace.Repository, error) {
	if len(repositories) == 0 || len(repositories) > project.MaxRepositories {
		return nil, fmt.Errorf("%w: link 1 to %d repositories", erp.IssueRepositoryRequired, project.MaxRepositories)
	}
	out := make([]workspace.Repository, 0, len(repositories))
	seen := map[string]bool{}
	for _, repository := range repositories {
		path, err := workspace.Resolve(ctx, repository.Path)
		if err != nil {
			return nil, fmt.Errorf("%w: repository %s: %w", erp.IssueRepositoryRequired, repository.Name, err)
		}
		if seen[path] {
			continue // Two links to one checkout share a workspace.
		}
		seen[path] = true
		repository.Path = path
		if strings.TrimSpace(repository.Name) == "" {
			repository.Name = filepath.Base(path)
		}
		out = append(out, repository)
	}
	return out, nil
}

func (s *Service) newExecution(req StartRequest, assignee, reviewer teammodel.Profile, attempt int) *execution {
	e := &execution{
		request:      req,
		assignee:     participant{profile: assignee, duty: coordination.DutyAssignee},
		reviewer:     participant{profile: reviewer, duty: coordination.DutyReviewer},
		pending:      map[coordination.Duty][]pendingMessage{},
		commentsSeen: map[string]bool{},
		receipts:     map[string]commentReceipt{},
		requests:     map[string]bool{},

		view: Execution{
			IssueID:         req.IssueID,
			IssueKey:        req.IssueKey,
			ProjectID:       req.ProjectID,
			Title:           req.Title,
			Attempt:         attempt,
			FirstAttempt:    1,
			MaxReviewRounds: s.maxRounds,
			Assignee:        ref(assignee, coordination.DutyAssignee),
			Reviewer:        ref(reviewer, coordination.DutyReviewer),
			Runs:            []Run{},
			Commands:        []Command{},
			Activity:        []Activity{},
			Messages:        []Message{},
			Reviews:         []collmodel.Review{},
		},
	}
	e.view.Repositories = repositoryStates(req.Repositories)
	return e
}

// retryError reports why a retry cannot continue this execution. Worktrees and
// native sessions are reused, so what they were built from must be unchanged.
// The model may change: it is chosen again for every turn.
func (e *execution) retryError(req StartRequest, assignee, reviewer teammodel.Profile) error {
	if !e.retryable() {
		return ErrAlreadyRunning
	}
	bound := len(e.checkouts) > 0
	if bound && (!slices.Equal(e.request.Repositories, req.Repositories) ||
		e.request.WorkspacePolicy != req.WorkspacePolicy || e.request.CommitPolicy != req.CommitPolicy) {
		return erp.IssueRetryChanged
	}
	if e.view.Cause == CauseEscalation && e.pendingCount() == 0 {
		// An escalation asks for a decision. Resuming it without one would
		// put the same question to the agents again.
		return erp.IssueEscalationNeedsDecision
	}
	if !e.prepared {
		// Preparation failures start no native turn and stay retryable.
		return nil
	}
	same := func(a, b teammodel.Profile) bool {
		return a.ID == b.ID && a.Username == b.Username && a.Harness == b.Harness &&
			a.Role == b.Role && a.KnowledgeRoot == b.KnowledgeRoot &&
			slices.Equal(a.Languages, b.Languages) && slices.Equal(a.Assigned, b.Assigned) &&
			slices.Equal(a.AssignedGroups, b.AssignedGroups)
	}
	if !same(e.assignee.profile, assignee) || !same(e.reviewer.profile, reviewer) ||
		e.request.Title != req.Title || e.request.Description != req.Description {
		return erp.IssueRetryChanged
	}
	if e.view.Attempt-e.firstAttempt()+1-e.escalatedSince(e.firstAttempt()) >= maxAttempts {
		return erp.IssueAttemptsExhausted
	}
	return nil
}

// escalatedSince counts the attempts from first on that ended in an escalation.
func (e *execution) escalatedSince(first int) int {
	n := 0
	for _, attempt := range e.view.EscalatedAttempts {
		if attempt >= first {
			n++
		}
	}
	return n
}

// reconfigure replaces the setup of an execution whose preparation did not
// finish. Bound worktrees are kept.
func (e *execution) reconfigure(req StartRequest, assignee, reviewer teammodel.Profile, project projectmodel.Project) {
	e.request = req
	e.assignee.profile, e.reviewer.profile = assignee, reviewer
	e.projectSnapshot = &project
	e.view.Title = req.Title
	e.view.Assignee, e.view.Reviewer = ref(assignee, coordination.DutyAssignee), ref(reviewer, coordination.DutyReviewer)
	if len(e.checkouts) > 0 {
		return
	}
	e.view.Repositories = repositoryStates(req.Repositories)
}

// useModels applies the Director's current model choice to a retry.
func (e *execution) useModels(assignee, reviewer string) {
	e.assignee.profile.Model, e.reviewer.profile.Model = assignee, reviewer
	e.view.Assignee.Model, e.view.Reviewer.Model = assignee, reviewer
}

func repositoryStates(repositories []workspace.Repository) []RepositoryState {
	out := make([]RepositoryState, 0, len(repositories))
	for _, r := range repositories {
		out = append(out, RepositoryState{ID: r.ID, Name: r.Name, Path: r.Path})
	}
	return out
}

var mentionPattern = regexp.MustCompile(`(?:^|[^\w@])@([a-z][a-z0-9_-]*)`)

func (e *execution) participantsByID(ids []string) []participant {
	var out []participant
	for _, p := range []participant{e.assignee, e.reviewer} {
		for _, id := range ids {
			if id != "" && p.profile.ID == id {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

func (e *execution) mentioned(body string) []participant {
	handles := map[string]bool{}
	for _, match := range mentionPattern.FindAllStringSubmatch(strings.ToLower(body), -1) {
		handles[match[1]] = true
	}
	var out []participant
	for _, p := range []participant{e.assignee, e.reviewer} {
		if handles[p.profile.Username] {
			out = append(out, p)
		}
	}
	return out
}

func (e *execution) pendingCount() int {
	return len(e.pending[coordination.DutyAssignee]) + len(e.pending[coordination.DutyReviewer])
}

// launchLocked starts the execution's worker. s.mu must be held.
func (s *Service) launchLocked(e *execution, phase Phase) error {
	if err := s.admitLocked(e, phase); err != nil {
		return err
	}
	s.startWorkerLocked(e)
	return nil
}

// admitLocked moves e into phase and makes it durable. On failure e is left in
// its previous phase and nothing runs.
func (s *Service) admitLocked(e *execution, phase Phase) error {
	previousPhase, previousDetail, previousCause := e.view.Phase, e.view.Detail, e.view.Cause
	e.transition(phase, "Starting")
	e.view.Error, e.view.Cause = "", ""
	if err := s.persistLocked(e); err != nil {
		e.view.Phase, e.view.Detail, e.view.Cause = previousPhase, previousDetail, previousCause
		return err
	}
	return nil
}

// startWorkerLocked runs an admitted execution.
func (s *Service) startWorkerLocked(e *execution) {
	ctx, cancel := context.WithCancel(s.ctx)
	e.running, e.cancel = true, cancel
	e.run++
	s.workers++
	go s.work(ctx, cancel, e, e.run)
}

func (s *Service) work(ctx context.Context, cancel context.CancelFunc, e *execution, run int) {
	defer s.finishWorker()
	defer cancel()
	trace := s.traceAttempt(e)
	s.traceBudget(ctx, trace)
	if trace != nil {
		e.runSpan = trace.Start(trace.Root(), "RUN", "execution.run", observability.SourceAeRuntime, "", map[string]string{"phase": string(e.view.Phase)})
		e.span = e.runSpan
	}
	err := s.execute(ctx, e)
	summary := s.readSummaryInputs(ctx, e)
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.traceRunEnd(e, err)
	if e.run != run || !e.running || e.view.Phase == PhaseAccepting {
		return // execute already handed the execution over.
	}
	e.running = false
	// A result that already reached review survives a concurrent shutdown.
	completed := err == nil && e.view.Phase == PhaseInReview
	// The first cause that ended the run decides its outcome. A later
	// successful save must not turn a failed one into an owner stop.
	if e.view.Cause == CauseCheckpoint {
		e.transition(PhaseFailed, "Progress could not be saved")
		e.view.Error = erp.IssueCheckpointFailed.Error()
		s.recordLocked(e, "lifecycle", "Runtime", "Execution failed: "+e.view.Error)
	} else if ctx.Err() != nil && !completed {
		switch e.view.Cause {
		case CauseOwnerStop:
			e.transition(PhaseStopped, "Stopped by the Director")
			s.recordLocked(e, "lifecycle", "Runtime", "Execution stopped by the Director")
		case CauseShutdown:
			e.transition(PhaseStopped, "Stopped by application shutdown")
			s.recordLocked(e, "lifecycle", "Runtime", "Execution stopped because the application shut down")
		default:
			// Nothing recorded an owner stop or a shutdown: do not blame the Director.
			e.transition(PhaseStopped, "Stopped before completion")
			s.recordLocked(e, "lifecycle", "Runtime", "Execution stopped without a recorded cause")
		}
	} else if err != nil {
		e.transition(PhaseFailed, "Execution failed")
		e.view.Error = executionError(err).Error()
		e.setCauseLocked(failureCause(err))
		if e.view.Cause == CauseEscalation {
			if !slices.Contains(e.view.EscalatedAttempts, e.view.Attempt) {
				e.view.EscalatedAttempts = append(e.view.EscalatedAttempts, e.view.Attempt)
			}
			s.recordLocked(e, "lifecycle", "Runtime", "Waiting for the Director's decision: "+e.view.Error+
				". The attempt does not count toward the retry limit")
		} else {
			s.recordLocked(e, "lifecycle", "Runtime", "Execution failed: "+e.view.Error)
		}
		if failure := preflightFailure(err); failure != nil {
			s.recordLocked(e, "preflight", "Runtime", failure.Report())
		}
	}
	if e.view.Phase == PhaseInReview && err == nil {
		if e.pendingCount() > 0 && !s.closing {
			if err := s.launchLocked(e, PhaseResponding); err != nil {
				e.view.Error = err.Error()
			}
			return
		}
		s.summarizeLocked(e, summary)
		if err := s.persistLocked(e); err != nil {
			e.view.Error = err.Error()
		}
		s.notify(e.view.IssueID)
		return
	}
	if e.persistErr == nil && (e.view.Phase == PhaseFailed || e.view.Phase == PhaseStopped) {
		s.summarizeLocked(e, summary)
	}
	if err := s.persistLocked(e); err != nil {
		e.view.Error = err.Error()
	}
}

// setCauseLocked records why the run ended unless an earlier cause is already
// recorded. s.mu must be held.
func (e *execution) setCauseLocked(cause Cause) {
	if e.view.Cause == "" {
		e.view.Cause = cause
	}
}

// failureCause names the cause of a failed run when it is an escalation, a turn
// limit or the budget; other failures have no named cause.
func failureCause(err error) Cause {
	var (
		stop      *turnStop
		escalated escalation
	)
	switch {
	case errors.As(err, &escalated):
		return CauseEscalation
	case errors.As(err, &stop):
		return CauseLimit
	case errors.Is(err, erp.IssueBudgetReached), errors.Is(err, erp.TurnBudgetReached), errors.Is(err, erp.IssueBudgetUnverifiable):
		return CauseBudget
	}
	return ""
}

func (s *Service) finishWorker() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.workers--
	s.closeDoneLocked()
}

// recordLocked appends an activity entry. s.mu must be held.
func (s *Service) recordLocked(e *execution, kind, actor, text string) {
	seq := 1
	if n := len(e.view.Activity); n > 0 {
		seq = e.view.Activity[n-1].Seq + 1
	}
	e.view.Activity = append(e.view.Activity, Activity{
		Seq:   seq,
		At:    now(),
		Kind:  kind,
		Actor: actor,
		Text:  text,
	})
	e.unsaved = true
	if over := len(e.view.Activity) - maxActivity; over > 0 {
		e.view.Activity = slices.Delete(e.view.Activity, 0, over)
	}
}

// changedLocked stamps the view and notifies listeners. s.mu must be held; the
// notifier never blocks.
func (s *Service) changedLocked(e *execution) {
	e.view.UpdatedAt = now()
	e.unsaved = true
	s.notify(e.view.IssueID)
}

// cloneLocked returns a copy that shares no memory with the execution.
func (s *Service) cloneLocked(e *execution) Execution {
	view := e.view
	view.Active = e.running
	view.PendingComments = e.pendingCount()
	view.EscalatedAttempts = slices.Clone(view.EscalatedAttempts)
	view.Repositories = slices.Clone(view.Repositories)
	for i := range view.Repositories {
		view.Repositories[i].Files = slices.Clone(view.Repositories[i].Files)
	}
	view.Runs = slices.Clone(view.Runs)
	for i := range view.Runs {
		if n := view.Runs[i].Context.NativeRequests; n != nil {
			value := *n
			view.Runs[i].Context.NativeRequests = &value
		}
		view.Runs[i].Usage = slices.Clone(view.Runs[i].Usage)
		for j := range view.Runs[i].Usage {
			usage := &view.Runs[i].Usage[j]
			usage.InputTokens = cloneInt64(usage.InputTokens)
			usage.CacheRead = cloneInt64(usage.CacheRead)
			usage.CacheWrite = cloneInt64(usage.CacheWrite)
			usage.UncachedInput = cloneInt64(usage.UncachedInput)
			usage.Reasoning = cloneInt64(usage.Reasoning)
			usage.Output = cloneInt64(usage.Output)
			usage.CostUSD = cloneFloat64(usage.CostUSD)
			usage.PeakContext = cloneInt64(usage.PeakContext)
		}
	}
	view.Commands = slices.Clone(view.Commands)
	for i := range view.Commands {
		view.Commands[i].ExitCode = cloneInt(view.Commands[i].ExitCode)
	}
	view.Activity = slices.Clone(view.Activity)
	view.Messages = slices.Clone(view.Messages)
	view.Reviews = slices.Clone(view.Reviews)
	return view
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneFloat64(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func ref(p teammodel.Profile, duty coordination.Duty) AgentRef {
	return AgentRef{
		ID:       p.ID,
		Name:     p.Name,
		Username: p.Username,
		Role:     p.Role,
		Harness:  p.Harness,
		Model:    p.Model,
		Duty:     duty,
	}
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
