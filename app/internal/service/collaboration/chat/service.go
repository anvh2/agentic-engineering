package chat

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	tracerapi "github.com/anvh2/agentic-engineering/app/api/tracer"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/go-logr/logr"
)

const nativePromptLimit = 256 << 10

type ACP interface {
	Run(context.Context, acpclient.Prompt, func(acpclient.Update), func(acpclient.Start)) (acpclient.Result, error)
	RespondPermission(scope, id, option string) error
	RespondDecision(scope, id string, answer acpclient.DecisionAnswer) error
	Close() error
}

// Steerer is an ACP that takes a message into a running turn (see
// acpclient.Pool.Steer). Without it every message waits for its own turn.
type Steerer interface {
	Steer(scope, text string, attachments []acpclient.Attachment) error
}

// Confirmer is an ACP that can ask the Owner to approve something in a
// running turn (see acpclient.Pool.Confirm). Without it nothing is approved.
type Confirmer interface {
	Confirm(ctx context.Context, scope, title, message string) (acpclient.DecisionResolution, error)
}

// AgentAccess issues the credentials a native session uses to reach the
// Antra CLI for one agent and project, and the context tools where the CLI
// cannot be reached. Ready reports whether credentials can
// be issued now; Issue returns the environment added to the adapter process,
// and release runs when that process ends.
type AgentAccess struct {
	Ready func() bool
	Issue func(agentID, projectID, conversationID int64, label string) (env map[string]string, release func())
	// Memory returns the context tools; false while the runtime starts.
	Memory func() (MemoryAccess, bool)
}

var (
	errStopped   = errors.New("stopped by the Owner")
	errTimeLimit = errors.New("chat time limit reached")
)

// The opening of a new native session names the role and where knowledge is.
// Nothing else is injected: the Antra CLI documents itself, and engineering
// knowledge is read on demand through it.
const (
	antraWithCLI = "You are operating inside Antra as the %s. Use the antra CLI for projects, team, issues, project documents and engineering knowledge; run antra --help, and `antra guide context-discovery` before you search.\n" +
		"Before engineering work (design, code, review or tests), run `antra knowledge show --required` and follow them; list the others with `antra knowledge list`. Draft documents are provisional guidance, not approval.\n"
	// leadPlanning is added for a Lead: an objective holds an initiative, and
	// the Owner's approval of it opens the work.
	leadPlanning = "As Lead, plan a feature or initiative before any code: `antra objective create`, then `antra documents create --type plan --objective <key>`, " +
		"and summarise it here. The Owner approves the objective in Antra; only then create its issues. " +
		"A change of scope, architecture or acceptance criteria needs a new revision and approval. " +
		"First read `antra guide lead-planning`; before issues, `antra guide lead-orchestration`.\n"
	antraWithoutCLI = "You are operating inside Antra as the %s. Engineering knowledge for this role is in %s.\n" +
		"Before engineering work (design, code, review or tests), read the documents its index.json marks required and follow them; read the others only when relevant. Draft documents are provisional guidance, not approval.\n"
)

// opening is the start of a new native session's first prompt: the role,
// where knowledge is and, for a Lead, how planning works.
func opening(role string, cli bool, knowledgeDir string) string {
	if !cli {
		return fmt.Sprintf(antraWithoutCLI, role, knowledgeDir)
	}
	text := fmt.Sprintf(antraWithCLI, role)
	if strings.EqualFold(role, "lead") {
		text += leadPlanning
	}
	return text
}

type Config struct {
	// Timeout bounds one chat turn from start to end.
	Timeout time.Duration
	// Silence stops a turn when the agent sends nothing for this long. Time
	// spent waiting for the Owner's approval does not count. Zero turns it
	// off.
	Silence time.Duration
	// Concurrency caps the chat turns running at once across all
	// conversations. Zero means DefaultConcurrency.
	Concurrency int
	CacheDir    string
}

// DefaultConcurrency is the cap on concurrent chat turns when none is set.
const DefaultConcurrency = 3

type Service interface {
	UseHistory(store Store)
	UsePreferences(read RolePreferences)
	// UseLaunchSettings sets how the Owner's native harness settings are
	// read. Without it every Claude session runs under the Optimized default
	// and saved exclusions are preferences.
	UseLaunchSettings(read LaunchSettingsReader)
	RunPrompt(ctx context.Context, req api.ChatPrompt, events api.ChatEvents) api.ChatResult
	RunAgentPrompt(ctx context.Context, req api.ChatAgentPrompt, events api.ChatEvents) api.ChatResult
	// AskSide answers a side question (/btw) about a conversation in a
	// one-shot session, without touching the conversation or its session.
	AskSide(ctx context.Context, req api.ChatAgentPrompt, inProgress string) api.ChatResult
	// SteerAgentPrompt sends a message into the turn running in the
	// conversation key names, and records it.
	SteerAgentPrompt(ctx context.Context, key api.ChatKey, text string, attachments []api.ChatAttachment, followUp *models.MessageFollowUp) error
	// StopPrompt stops the Harness console's turn of this harness.
	StopPrompt(harness models.Harness)
	// StopChat stops only the turn running in the conversation key names.
	StopChat(key api.ChatKey)
	// Capacity is the number of chat turns that may run at once.
	Capacity() int
	RespondPermission(ctx context.Context, key api.ChatKey, requestID, optionID string) error
	RespondDecision(ctx context.Context, key api.ChatKey, requestID string, answer acpclient.DecisionAnswer) error
	// Confirm asks the Owner to approve what message describes, as a Decision
	// card in the turn running in the conversation key names, and waits.
	Confirm(ctx context.Context, key api.ChatKey, title, message string) (acpclient.DecisionResolution, error)
	UseAgentAccess(access AgentAccess)
	OpenTerminal(ctx context.Context, harness models.Harness, path, dir string) error
	Conversation(ctx context.Context, key api.ChatKey) (api.ChatConversation, error)
	Conversations(ctx context.Context, key api.ChatKey) ([]api.ConversationSummary, error)
	NewConversation(ctx context.Context, key api.ChatKey) (api.ConversationSummary, error)
	RenameConversation(ctx context.Context, key api.ChatKey, title string) error
	ArchiveConversation(ctx context.Context, key api.ChatKey) error
	RestoreConversation(ctx context.Context, key api.ChatKey) error
	DeleteConversation(ctx context.Context, key api.ChatKey) error
	Note(ctx context.Context, key api.ChatKey, prompt, reply string) error
	ChooseRepository(ctx context.Context, key api.ChatKey, directory string) error
	Usage(ctx context.Context) (api.ChatUsageSummary, error)
	Trace(ctx context.Context, key api.ChatKey) (tracerapi.View, error)
	Traces(ctx context.Context, projectID int64) ([]tracerapi.ChatTraceSummary, error)
	Close() error
}

type Store interface {
	Conversation(ctx context.Context, kind models.ConversationType, refID string, projectID *int64) (models.Conversation, error)
	ConversationByID(ctx context.Context, id int64) (models.Conversation, error)
	CreateConversation(ctx context.Context, conversation models.Conversation) (models.Conversation, error)
	AgentConversations(ctx context.Context, agentID int64, projectID *int64) ([]api.ConversationRow, error)
	EnsureConversation(ctx context.Context, conversation models.Conversation) (models.Conversation, error)
	SaveConversationMetadata(ctx context.Context, id int64, metadata models.ConversationMetadata) error
	// ArchiveConversation and DeleteAgentConversation refuse the primary one of
	// an unfinished objective with a store.PrimaryConversationError.
	ArchiveConversation(ctx context.Context, id int64, metadata models.ConversationMetadata) error
	DeleteAgentConversation(ctx context.Context, id int64) error
	ChatMessages(ctx context.Context, conversationID int64, limit int) ([]models.Message, error)
	AppendChatMessages(ctx context.Context, conversationID int64, entries []api.ChatEntry) error
	ChatUsage(ctx context.Context) ([]api.ChatUsageRow, int64, error)
	LastSessionCost(ctx context.Context, conversationID int64, sessionID string) (int64, error)
	ConversationUsage(ctx context.Context, conversationID int64) ([]models.Usage, error)
	ChatTraceRows(ctx context.Context, projectID *int64, limit int) ([]api.ChatTraceRow, error)
}

type RolePreferences func(ctx context.Context, role string, harness models.Harness) ([]string, error)

// LaunchSettingsReader returns the Owner's choices that shape a launch.
type LaunchSettingsReader func(ctx context.Context) (agent.LaunchSettings, error)

type service struct {
	log       logr.Logger
	cfg       Config
	acp       ACP
	knowledge knowledgeapi.Loader

	metadataMu  sync.Mutex
	mu          sync.Mutex
	history     Store
	preferences RolePreferences
	settings    LaunchSettingsReader
	access      AgentAccess
	// active holds the running turns by approval scope: one per conversation,
	// and one for each harness console.
	active map[string]context.CancelCauseFunc
	busy   map[int64]bool
	// sides are the side questions running, each in a session of its own.
	sides  map[*func(error)]struct{}
	closed bool
	runs   sync.WaitGroup
}

func New(cfg Config, logger logr.Logger, pool ACP, load knowledgeapi.Loader) Service {
	return &service{
		log:       logger,
		cfg:       cfg,
		acp:       pool,
		knowledge: load,
		active:    map[string]context.CancelCauseFunc{},
	}
}

func (h *service) removeTemporaryDirectory(path string) {
	if err := os.RemoveAll(path); err != nil {
		h.log.Error(err, "remove temporary console directory", "path", path)
	}
}

func consoleTarget(ctx context.Context, name, path, dir string) (string, string, error) {
	if name != string(models.HarnessClaude) && name != string(models.HarnessCodex) {
		return "", "", errors.New("unsupported native harness")
	}
	if strings.HasPrefix(dir, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", fmt.Errorf("find home directory: %w", err)
		}
		dir = filepath.Join(home, dir[2:])
	}
	if !filepath.IsAbs(dir) {
		return "", "", errors.New("choose an absolute working directory")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", "", fmt.Errorf("%w: inspect working directory: %w", erp.WorkingFolderUnavailable, err)
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("%w: working directory is not a directory", erp.WorkingFolderUnavailable)
	}
	status := discovery.Scan(ctx, name, path)
	if status.State != "CONNECTED" {
		return "", "", fmt.Errorf("%w: native CLI is %s", erp.HarnessLoginUnverified, status.State)
	}
	return status.Path, dir, nil
}

func (h *service) RunPrompt(ctx context.Context, req api.ChatPrompt, events api.ChatEvents) api.ChatResult {
	if strings.TrimSpace(req.Text) == "" || len(req.Text) > nativePromptLimit {
		return api.ChatResult{Error: "prompt is empty or too long"}
	}
	// The console has no role, so it gets the harness's launch without role
	// preferences: the same isolation as every other session Antra starts.
	settings, err := h.launchSettings(ctx)
	if err != nil {
		return api.ChatResult{Error: err.Error()}
	}
	launch, err := agent.ResolveLaunch(harnessKind(req.Harness), false, agent.LaunchPreferences{Isolation: settings.Isolation, RequireExclusions: settings.RequireExclusions})
	if err != nil {
		return api.ChatResult{Error: err.Error()}
	}
	key := api.ChatKey{Harness: req.Harness}
	return h.recorded(ctx, key, agent.Kind(req.Harness).Label(), req.Text, models.MessageMetadata{}, events, h.beginRun, func(ctx context.Context, events api.ChatEvents, _ api.ChatConversation) runResult {
		params := runParams{ChatPrompt: req, conversation: "console", approvalScope: approvalScope(key), launch: launch}
		return h.runPrompt(ctx, params, events.Chat)
	})
}

// turnContext bounds one turn by the time limit and the silence watchdog.
func (h *service) turnContext(ctx context.Context) (context.Context, func(error)) {
	ctx, cancelTimeout := context.WithTimeoutCause(ctx, h.cfg.Timeout, errTimeLimit)
	ctx, cancelCause := context.WithCancelCause(ctx)
	dog := startWatchdog(h.cfg.Silence, cancelCause)
	ctx = context.WithValue(ctx, watchdogKey{}, dog)
	return ctx, func(cause error) {
		dog.stop()
		cancelCause(cause)
		cancelTimeout()
	}
}

// beginRun registers the turn of the conversation key names and returns its
// context. A conversation runs one turn, and no more than the configured
// number of turns run at once.
func (h *service) beginRun(ctx context.Context, key api.ChatKey) (context.Context, func(), error) {
	scope := approvalScope(key)
	ctx, cancel := h.turnContext(ctx)
	h.mu.Lock()
	limit := h.Capacity()
	switch {
	case h.closed:
		h.mu.Unlock()
		cancel(nil)
		return nil, nil, errors.New("chat is closed")
	case h.active[scope] != nil:
		h.mu.Unlock()
		cancel(nil)
		return nil, nil, errors.New("A turn is already running in this conversation")
	case len(h.active) >= limit:
		running := len(h.active)
		h.mu.Unlock()
		cancel(nil)
		return nil, nil, fmt.Errorf("%d chats are running; send this when one ends", running)
	}
	h.active[scope] = cancel
	h.runs.Add(1)
	h.mu.Unlock()
	end := func() {
		cancel(nil)
		h.mu.Lock()
		delete(h.active, scope)
		h.mu.Unlock()
		h.runs.Done()
	}
	return ctx, end, nil
}

type runParams struct {
	api.ChatPrompt
	launch        agent.LaunchConfig
	model         string
	knowledgeDir  string
	conversation  string
	followUp      string
	resume        string
	onStart       func(acpclient.Start)
	approvalScope string
	environment   func() (map[string]string, func())
	tools         func() (acpclient.MCPServer, func())
	attachments   []acpclient.Attachment
}

// approvalScope names the conversation allowed to answer a turn's permission
// requests. Decisions from any other conversation are refused.
func approvalScope(key api.ChatKey) string {
	return fmt.Sprintf("chat:%d:%s:%d:%d", key.AgentID, key.Harness, key.ProjectID, key.ConversationID)
}

func (h *service) RespondPermission(_ context.Context, key api.ChatKey, requestID, optionID string) error {
	if !key.Valid() {
		return erp.Invalidf("unknown conversation")
	}
	return pendingError(h.acp.RespondPermission(approvalScope(key), strings.TrimSpace(requestID), strings.TrimSpace(optionID)))
}

// RespondDecision delivers the Owner's answer to a form the agent asked in
// the conversation identified by key, under the same scope rule as a
// permission decision.
func (h *service) RespondDecision(_ context.Context, key api.ChatKey, requestID string, answer acpclient.DecisionAnswer) error {
	if !key.Valid() {
		return erp.Invalidf("unknown conversation")
	}
	return pendingError(h.acp.RespondDecision(approvalScope(key), strings.TrimSpace(requestID), answer))
}

func (h *service) Confirm(ctx context.Context, key api.ChatKey, title, message string) (acpclient.DecisionResolution, error) {
	logger := h.log.WithName("Chat.Confirm").WithValues("conversation_id", key.ConversationID)
	confirmer, ok := h.acp.(Confirmer)
	if !ok || !key.Valid() {
		return acpclient.DecisionResolution{}, errNoLiveTurn
	}
	resolution, err := confirmer.Confirm(ctx, approvalScope(key), title, message)
	if errors.Is(err, acpclient.ErrNoLiveTurn) {
		return acpclient.DecisionResolution{}, errNoLiveTurn
	}
	if err != nil {
		logger.Error(err, "ACP.Confirm")
		return acpclient.DecisionResolution{}, erp.Internal
	}
	return resolution, nil
}

// pendingError words a refused decision for the Owner.
func pendingError(err error) error {
	switch {
	case errors.Is(err, acpclient.ErrApprovalNotPending):
		return errors.New("this request is no longer waiting: it was already answered, expired or the turn ended")
	case errors.Is(err, acpclient.ErrApprovalOption):
		return errors.New("the agent did not offer this choice")
	}
	return err
}

func (h *service) UseAgentAccess(access AgentAccess) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.access = access
}

func (h *service) runPrompt(ctx context.Context, req runParams, emit func(string, string, string)) runResult {
	return runResult{ChatResult: h.runHarness(ctx, req, emit), harness: req.Harness}
}

func (h *service) runHarness(ctx context.Context, req runParams, emit func(string, string, string)) api.ChatResult {
	name, path, dir, prompt := string(req.Harness), req.BinaryPath, req.Directory, req.Text
	chosenModel, knowledgeDir := req.model, req.knowledgeDir
	if strings.TrimSpace(prompt) == "" || len(prompt) > nativePromptLimit {
		return api.ChatResult{Error: "prompt is empty or too long"}
	}
	var err error
	standalone := strings.TrimSpace(dir) == ""
	if standalone && knowledgeDir != "" {
		dir = knowledgeDir
	} else if standalone {
		dir, err = os.MkdirTemp("", "ae-chat-*")
		if err != nil {
			return h.failure(err, "create a temporary chat directory")
		}
		defer h.removeTemporaryDirectory(dir)
	}
	path, dir, err = consoleTarget(ctx, name, path, dir)
	if err != nil {
		return h.failure(err, "prepare the native harness")
	}
	stream := &chatStream{name: name}
	if emit != nil {
		stream.emit = func(kind, body string) { emit(name, kind, body) }
	}
	acpPrompt := acpclient.Prompt{
		Harness:         name,
		NativePath:      path,
		Directory:       dir,
		Text:            prompt,
		Conversation:    req.conversation,
		FollowUp:        req.followUp,
		ResumeSessionID: req.resume,
		Model:           chosenModel,
		Launch:          req.launch,
		ApprovalScope:   req.approvalScope,
		Environment:     req.environment,
		Tools:           req.tools,
		Attachments:     req.attachments,
	}
	return h.runACP(ctx, acpPrompt, stream, req.onStart)
}

func (h *service) runACP(ctx context.Context, req acpclient.Prompt, stream *chatStream, onStart func(acpclient.Start)) api.ChatResult {
	stream.activity("Connecting to " + req.Harness + " ACP…")
	dog := watchdogFrom(ctx)
	var peak atomic.Int64
	updates := func(update acpclient.Update) {
		dog.observe(update)
		if update.Usage != nil {
			raise(&peak, int64(update.Usage.Used))
		}
		if update.Activity != "" {
			stream.activity(update.Activity)
		}
		stream.text(update.Text)
		stream.tool(update.ToolID, update.Label, update.Status, update.Output)
		stream.permission(update.Permission, update.PermissionResolved)
		stream.decision(update.Decision, update.DecisionResolved)
		if update.Usage != nil && stream.emit != nil {
			body, err := json.Marshal(update.Usage)
			if err != nil {
				h.log.Error(err, "encode ACP usage notification")
				return
			}
			stream.emit("acp-usage", string(body))
		}
	}
	started := func(state acpclient.Start) {
		dog.touch()
		if state.SessionID != "" && stream.emit != nil {
			stream.emit("acp-session", state.SessionID)
		}
		switch {
		case state.Reused:
			stream.activity("ACP session reused")
		case state.Resumed:
			stream.activity("Resumed the previous native session")
		case req.ResumeSessionID != "":
			stream.activity("The previous session could not be resumed; starting a new one")
		default:
			stream.activity("ACP session created")
		}
		if onStart != nil {
			onStart(state)
		}
	}
	outcome, err := h.acp.Run(ctx, req, updates, started)
	result := api.ChatResult{
		Output:         stream.answer.String(),
		SessionID:      outcome.SessionID,
		SessionReused:  outcome.SessionReused,
		SessionResumed: outcome.SessionResumed,
		Commands:       outcome.Commands,
		ACPUsage:       outcome.Usage,
		ACPContext:     outcome.Context,
		ACPCostCurrent: outcome.CostCurrent,
	}
	if outcome.Context != nil {
		raise(&peak, int64(outcome.Context.Used))
	}
	result.PeakContextTokens = peak.Load()
	result.Error = h.turnError(ctx, req.Harness, outcome, err)
	return result
}

func raise(peak *atomic.Int64, value int64) {
	for {
		current := peak.Load()
		if value <= current || peak.CompareAndSwap(current, value) {
			return
		}
	}
}

// resumeHint says how the Owner picks a stopped turn back up. The session's
// ID is kept with the conversation, so the next message resumes it.
func resumeHint(outcome acpclient.Result) string {
	if outcome.SessionID == "" {
		return " Send the message again to retry."
	}
	return " Send a message to continue in the same session."
}

// turnError explains why a turn did not end normally. It keeps the first
// cause (the Owner's stop, the time limit, an approval outcome, an adapter or
// protocol failure) instead of reporting one generic message.
func (h *service) turnError(ctx context.Context, harness string, outcome acpclient.Result, err error) string {
	label := agent.Kind(harness).Label()
	last := outcome.Approval.Last
	if ctx.Err() != nil {
		switch cause := context.Cause(ctx); {
		case errors.Is(cause, errStopped) && last != nil && last.Outcome == acpclient.ApprovalStopped:
			return "Stopped while waiting for your approval. Nothing was approved."
		case errors.Is(cause, errStopped):
			return "Stopped. The turn was cancelled at your request."
		case errors.Is(cause, errTimeLimit) && watchdogFrom(ctx).waiting():
			return fmt.Sprintf("The turn reached the chat time limit (%s) while waiting for your approval and was stopped. Nothing was approved.", h.cfg.Timeout) + resumeHint(outcome)
		case errors.Is(cause, errTimeLimit):
			return fmt.Sprintf("The turn reached the chat time limit (%s) and was stopped.", h.cfg.Timeout) + resumeHint(outcome)
		case errors.Is(cause, errSilent):
			return fmt.Sprintf("%s sent nothing for %s, so the turn was stopped.", label, h.cfg.Silence) + resumeHint(outcome)
		case errors.Is(cause, errClosing):
			return "Antra closed while this turn was running." + resumeHint(outcome)
		default:
			return "ACP prompt cancelled or timed out"
		}
	}
	if errors.Is(err, acpclient.ErrCommandUnavailable) {
		return "Command unavailable in current ACP session"
	}
	if modelErr := (*acpclient.ModelError)(nil); errors.As(err, &modelErr) {
		h.log.Error(errors.New("ACP model selection failed"), "select ACP model", "harness", harness, "reason", modelErr.Err.Error())
		return "Model selection failed: " + modelErr.Error() + ". Choose another model or Default in the agent settings."
	}
	if adapterErr, ok := acpadapter.As(err); ok {
		h.log.Error(errors.New("ACP adapter unavailable"), "run ACP prompt", "harness", harness, "kind", adapterErr.Kind)
		return adapterErr.Public() + ". " + adapterErr.Advice()
	}
	if last != nil && (err != nil || outcome.StopReason == "cancelled") {
		switch {
		case last.Outcome == acpclient.ApprovalTimedOut:
			return "No decision was made on the request in time, so " + label + " stopped this turn. Send the message again to retry."
		case last.Outcome == acpclient.ApprovalDisconnected:
			return label + " disconnected while waiting for your decision. Send the message again to retry."
		case last.Outcome == acpclient.ApprovalUnattended:
			return "The adapter asked for approval or input during this turn, but this conversation cannot answer requests. For repository edits, use a Working issue with the standard sandbox."
		case last.Rejected():
			return "You declined the request, so " + label + " stopped this turn."
		}
	}
	if err != nil {
		code, message, adapterError := acpclient.AdapterError(err)
		switch {
		case adapterError && code == acpclient.CodeAuthRequired:
			return label + " needs you to sign in again. Run the " + label + " CLI in a terminal, sign in, then retry."
		case adapterError:
			h.log.Error(errors.New("ACP request failed"), "run ACP prompt", "harness", harness, "code", code)
			return fmt.Sprintf("%s reported an error (code %d): %s", label, code, clipMessage(message))
		case errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) || strings.Contains(err.Error(), "peer connection closed"):
			h.log.Error(errors.New("ACP adapter exited"), "run ACP prompt", "harness", harness, "error_type", fmt.Sprintf("%T", err))
			return "The " + label + " adapter exited unexpectedly during the turn. Send the message again to start a fresh session."
		default:
			h.log.Error(errors.New("ACP request failed"), "run ACP prompt", "harness", harness, "error_type", fmt.Sprintf("%T", err))
			return "ACP request failed; verify the native login and adapter installation"
		}
	}
	switch outcome.StopReason {
	case "end_turn":
		return ""
	case "cancelled":
		return "ACP stopped: cancelled. The adapter did not report why. Check the harness diagnostics before retrying."
	case "max_tokens":
		return label + " stopped: the response reached its token limit."
	case "max_turn_requests":
		return label + " stopped: the turn reached its request limit."
	case "refusal":
		return label + " refused to continue this request."
	}
	return "ACP stopped: " + outcome.StopReason
}

func clipMessage(message string) string {
	message = strings.TrimSpace(message)
	if len(message) > 240 {
		cut := 240
		for cut > 0 && !utf8.RuneStart(message[cut]) {
			cut--
		}
		message = message[:cut] + "…"
	}
	return message
}

func (h *service) failure(err error, operation string) api.ChatResult {
	h.log.Error(err, "chat operation failed", "operation", operation)
	if reason := erp.Public(err); reason != erp.Internal {
		return api.ChatResult{Error: "Unable to " + operation + ": " + reason.Error()}
	}
	return api.ChatResult{Error: "Unable to " + operation}
}

func (h *service) StopPrompt(name models.Harness) {
	h.stop(api.ChatKey{Harness: name})
}

func (h *service) StopChat(key api.ChatKey) {
	if key.Valid() {
		h.stop(key)
	}
}

func (h *service) Capacity() int {
	if h.cfg.Concurrency <= 0 {
		return DefaultConcurrency
	}
	return h.cfg.Concurrency
}

func (h *service) stop(key api.ChatKey) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if cancel := h.active[approvalScope(key)]; cancel != nil {
		cancel(errStopped)
	}
}

func (h *service) Close() error {
	h.mu.Lock()
	h.closed = true
	for _, cancel := range h.active {
		cancel(errClosing)
	}
	for cancel := range h.sides {
		(*cancel)(errClosing)
	}
	h.mu.Unlock()
	err := h.acp.Close()
	h.runs.Wait()
	return err
}

func (h *service) OpenTerminal(ctx context.Context, harness models.Harness, path, dir string) error {
	if err := agent.NativeLaunchAllowed(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, h.cfg.Timeout)
	defer cancel()
	path, dir, err := consoleTarget(ctx, string(harness), path, dir)
	if err != nil {
		return err
	}
	quote := func(value string) string {
		return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
	}
	command := "cd " + quote(dir) + " && " + quote(path)
	return exec.CommandContext(
		ctx, "osascript",
		"-e", "on run argv",
		"-e", "tell application \"Terminal\" to do script (item 1 of argv)",
		"-e", "tell application \"Terminal\" to activate",
		"-e", "end run", command,
	).Run()
}

func (h *service) RunAgentPrompt(ctx context.Context, req api.ChatAgentPrompt, events api.ChatEvents) api.ChatResult {
	if strings.TrimSpace(req.Text) == "" || len(req.Text) > nativePromptLimit {
		return api.ChatResult{Error: "prompt is empty or too long"}
	}
	key := api.ChatKey{AgentID: req.AgentID, ProjectID: req.ProjectID, ConversationID: req.ConversationID}
	scope := "all"
	if req.ProjectID != 0 {
		scope = strconv.FormatInt(req.ProjectID, 10)
	}
	req.Knowledge.AgentID = strconv.FormatInt(req.AgentID, 10)
	files, saved, err := h.saveAttachments(req.AgentID, req.Attachments)
	if err != nil {
		return h.failure(err, "attach the files")
	}
	result := h.recorded(ctx, key, req.Author, req.Text, models.MessageMetadata{Attachments: saved, FollowUp: req.FollowUp}, events, h.beginRun, func(ctx context.Context, events api.ChatEvents, earlier api.ChatConversation) runResult {
		// The stored conversation is part of the identity: its own session,
		// working directory and decisions, never another conversation's.
		req.ConversationID = earlier.ConversationID
		identity, err := json.Marshal([]string{scope, req.Knowledge.AgentID, strconv.FormatInt(earlier.ConversationID, 10)})
		if err != nil {
			return runResult{ChatResult: h.failure(err, "identify the conversation")}
		}
		return h.runAgentPrompt(ctx, req, string(identity), earlier, files, events)
	})
	result.ProviderLimited = result.Error != "" && agent.ProviderLimited(result.Error)
	return result
}

// Words the composer reads to hold a message until the running turn ends.
var (
	errNoLiveTurn          = errors.New("no turn is running in this conversation")
	errSteeringUnsupported = errors.New("this agent does not take messages while it works")
)

func (h *service) SteerAgentPrompt(ctx context.Context, key api.ChatKey, text string, attachments []api.ChatAttachment, followUp *models.MessageFollowUp) error {
	logger := h.log.WithName("Chat.SteerAgentPrompt")
	if key.AgentID == 0 || key.ConversationID == 0 {
		return erp.Invalidf("unknown conversation")
	}
	if strings.TrimSpace(text) == "" || len(text) > nativePromptLimit {
		return erp.Invalidf("prompt is empty or too long")
	}
	history, err := h.store(key)
	if err != nil {
		return err
	}
	if !h.isBusy(key.ConversationID) {
		return errNoLiveTurn
	}
	steerer, ok := h.acp.(Steerer)
	if !ok {
		return errSteeringUnsupported
	}
	files, saved, err := h.saveAttachments(key.AgentID, attachments)
	if err != nil {
		if reason := erp.Public(err); reason != erp.Internal {
			return reason
		}
		logger.Error(err, "save attachments")
		return erp.Internal
	}
	err = steerer.Steer(approvalScope(key), text, files)
	if errors.Is(err, acpclient.ErrNoLiveTurn) {
		return errNoLiveTurn
	}
	if errors.Is(err, acpclient.ErrSteeringUnsupported) {
		return errSteeringUnsupported
	}
	if err != nil {
		logger.Error(err, "send the message into the running turn")
		return erp.Internal
	}
	entry := question(text, saved...)
	entry.Message.Metadata.Steered = true
	entry.Message.Metadata.FollowUp = followUp
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), historyTimeout)
	defer cancel()
	if err := history.AppendChatMessages(saveCtx, key.ConversationID, []api.ChatEntry{entry}); err != nil {
		logger.Error(err, "Store.AppendChatMessages", "conversation_id", key.ConversationID)
		return errors.New("the message reached the agent but could not be saved")
	}
	return nil
}

func (h *service) runAgentPrompt(ctx context.Context, req api.ChatAgentPrompt, conversationKey string, earlier api.ChatConversation, files []acpclient.Attachment, events api.ChatEvents) runResult {
	name, path, modelName, request, prompt := string(req.Harness), req.BinaryPath, req.Model, req.Knowledge, req.Text
	// One read of the Owner's settings decides this turn's launch and its
	// knowledge, so a change made meanwhile cannot mix two configurations.
	settings, err := h.launchSettings(ctx)
	if err != nil {
		return runResult{ChatResult: h.failure(err, "read the native harness settings")}
	}
	launch, err := h.launchWith(ctx, settings, req.Harness, request.Role)
	if errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		h.log.Error(err, "refuse chat prompt", "harness", name)
		return runResult{
			ChatResult: api.ChatResult{
				Error: "This role has skill exclusions that " + agent.Kind(name).Label() + " cannot enforce, and Settings requires saved exclusions. Remove them in the role's native capabilities, treat them as preferences in Settings, or chat through Claude.",
			},
		}
	} else if err != nil {
		return runResult{ChatResult: h.failure(err, "resolve the role's launch configuration")}
	}
	if len(launch.UnenforcedSkills) > 0 && events.Chat != nil {
		events.Chat(name, "activity", fmt.Sprintf("%d saved skill exclusion(s) of this role are not applied: %s cannot enforce them.", len(launch.UnenforcedSkills), agent.Kind(name).Label()))
	}
	// Knowledge is written to one directory per conversation, so a live
	// native session keeps reading the same paths and no turn re-sends them.
	request.OnDemand = true
	request.InlineMandatory = settings.InlineChatKnowledge
	request.MaterializeDir = h.knowledgeDirectory(name, conversationKey)
	if err := os.RemoveAll(request.MaterializeDir); err != nil {
		return runResult{ChatResult: h.failure(err, "refresh the knowledge directory")}
	}
	selected, err := h.knowledge(ctx, request)
	if err != nil {
		return runResult{ChatResult: h.failure(err, "load engineering knowledge")}
	}
	runID := fmt.Sprintf("%d", time.Now().UnixNano())
	record := func(event knowledgeapi.KnowledgeTraceEvent) {
		event.RunID = runID
		event.AgentID = request.AgentID
		event.At = time.Now().UTC().Format(time.RFC3339Nano)
		if events.Knowledge != nil {
			events.Knowledge(event)
		}
		selected.Events = append(selected.Events, event)
	}
	initial := selected.Events
	selected.Events = nil
	for _, event := range initial {
		if event.Kind == "selected.injected" {
			event.Kind = "selected.selected"
		}
		record(event)
	}

	h.mu.Lock()
	access := h.access
	h.mu.Unlock()
	cli := access.Issue != nil && access.Ready != nil && access.Ready()
	environment := func() (map[string]string, func()) {
		env, release := map[string]string{}, func() {}
		if cli {
			issued, done := access.Issue(req.AgentID, req.ProjectID, req.ConversationID, "chat")
			for key, value := range issued {
				env[key] = value
			}
			if done != nil {
				release = done
			}
		}
		env["ANTRA_KNOWLEDGE_DIR"] = selected.Directory
		return env, release
	}
	role := strings.TrimSpace(request.Role)
	if role == "" {
		role = "agent"
	}
	var contextText strings.Builder
	contextText.WriteString(opening(role, cli, selected.Directory))
	memory, hasMemory := memoryAccess(access, req)
	if hasMemory {
		contextText.WriteString(memoryOpening)
	}
	if selected.Bootstrap != "" {
		// The Owner chose to inline the mandatory tier, as Working does.
		contextText.WriteString("\nMandatory engineering knowledge, already loaded; follow it:\n" + selected.Bootstrap)
	}
	recalled, remembered := recap(earlier.Messages, req.Author)
	if recalled != "" {
		contextText.WriteString("\n" + recalled)
	}
	contextText.WriteString("\n--- User request ---\n" + prompt)

	if conversationKey != "" && strings.TrimSpace(request.RepositoryDir) == "" {
		digest := sha256.Sum256([]byte(name + "\x00" + conversationKey))
		request.RepositoryDir = filepath.Join(h.cfg.CacheDir, "acp-chat", fmt.Sprintf("%x", digest[:12]))
		if mkdirErr := os.MkdirAll(request.RepositoryDir, 0700); mkdirErr != nil {
			return runResult{ChatResult: h.failure(mkdirErr, "create a conversation directory")}
		}
	}
	// A turn in a live or resumed native session carries the request alone.
	followUp := prompt
	if strings.HasPrefix(strings.TrimSpace(prompt), "/") {
		followUp = strings.TrimSpace(prompt)
	}
	if conversationKey != "" {
		languages := append([]string(nil), request.Languages...)
		assigned := append([]string(nil), request.Assigned...)
		sort.Strings(languages)
		sort.Strings(assigned)
		parts := []string{request.Root, request.AgentID, request.Role, selected.PackID, selected.Version, selected.Revision, selected.Bootstrap, strings.Join(languages, ","), strings.Join(assigned, ","), "model:" + normalizedModel(modelName)}
		if fingerprint := launch.Fingerprint(); fingerprint != agent.LaunchNative {
			parts = append(parts, "launch:"+fingerprint)
		}
		identity := strings.Join(parts, "\x00")
		fingerprint := sha256.Sum256([]byte(identity))
		conversationKey += fmt.Sprintf(":%x", fingerprint[:])
	}
	scopeDigest := sha256.Sum256([]byte(name + "\x00" + request.RepositoryDir + "\x00" + conversationKey))
	scope := fmt.Sprintf("%x", scopeDigest[:16])
	resume := ""
	if previous := earlier.LatestSession; previous != nil && previous.Scope == scope {
		resume = previous.SessionID
	}
	started := func(state acpclient.Start) {
		if !state.Reused && !state.Resumed {
			for _, event := range initial {
				if event.Kind == "selected.injected" {
					record(event)
				}
			}
			if remembered > 0 && events.Chat != nil {
				events.Chat(name, "activity", fmt.Sprintf("Restored %d earlier messages (about %d tokens)", remembered, (len(recalled)+3)/4))
			}
		}
		record(knowledgeapi.KnowledgeTraceEvent{Kind: "execution.started"})
	}
	params := runParams{
		ChatPrompt: api.ChatPrompt{
			Harness:    req.Harness,
			BinaryPath: path,
			Directory:  request.RepositoryDir,
			Text:       contextText.String(),
		},
		launch:        launch,
		model:         modelName,
		knowledgeDir:  selected.Directory,
		onStart:       started,
		conversation:  conversationKey,
		followUp:      followUp,
		resume:        resume,
		approvalScope: approvalScope(api.ChatKey{AgentID: req.AgentID, ProjectID: req.ProjectID, ConversationID: req.ConversationID}),
		environment:   environment,
		attachments:   files,
	}
	endMemory := func() *models.TurnContext { return nil }
	if hasMemory {
		params.tools = memory.server(req.ConversationID)
		endMemory = memory.Chats.Begin(req.ConversationID, req.ProjectID)
	}
	result := h.runPrompt(ctx, params, events.Chat)
	result.memory = endMemory()
	result.scope = scope
	result.RunID = runID
	estimate := contextText.Len()
	if result.SessionReused || result.SessionResumed {
		estimate = len(followUp)
	}
	result.EstimatedContextTokens = int64((estimate + 3) / 4)
	outcome := "execution.completed"
	if result.Error != "" {
		outcome = "execution.failed"
	}
	// A listed document is not a read one. These are the documents the agent
	// read through the antra CLI during this turn.
	for _, id := range observedKnowledgeReads(selected.Directory) {
		record(knowledgeapi.KnowledgeTraceEvent{Kind: observedRead, DocumentID: id})
	}
	record(knowledgeapi.KnowledgeTraceEvent{Kind: outcome})
	result.KnowledgeEvents = selected.Events
	return result
}

// knowledgeDirectory is where one conversation's knowledge is written. It
// stays the same for the life of the conversation's native session.
func (h *service) knowledgeDirectory(harness, conversationKey string) string {
	base := h.cfg.CacheDir
	if base == "" {
		base = os.TempDir()
	}
	digest := sha256.Sum256([]byte(harness + "\x00" + conversationKey))
	return filepath.Join(base, "acp-knowledge", fmt.Sprintf("%x", digest[:12]))
}

func harnessKind(harness models.Harness) agent.Kind {
	if harness == models.HarnessCodex {
		return agent.Codex
	}
	return agent.Claude
}

func (h *service) launch(ctx context.Context, harness models.Harness, role string) (agent.LaunchConfig, error) {
	settings, err := h.launchSettings(ctx)
	if err != nil {
		return agent.LaunchConfig{}, err
	}
	return h.launchWith(ctx, settings, harness, role)
}

func (h *service) launchWith(ctx context.Context, settings agent.LaunchSettings, harness models.Harness, role string) (agent.LaunchConfig, error) {
	kind := harnessKind(harness)
	h.mu.Lock()
	read := h.preferences
	h.mu.Unlock()
	var preferences agent.LaunchPreferences
	if read != nil {
		excluded, err := read(ctx, role, harness)
		if err != nil {
			return agent.LaunchConfig{}, fmt.Errorf("read role launch preferences: %w", err)
		}
		preferences.ExcludedSkills = excluded
	}
	preferences.Isolation, preferences.RequireExclusions = settings.Isolation, settings.RequireExclusions
	return agent.ResolveLaunch(kind, false, preferences)
}

func (h *service) launchSettings(ctx context.Context) (agent.LaunchSettings, error) {
	h.mu.Lock()
	read := h.settings
	h.mu.Unlock()
	if read == nil {
		return agent.LaunchSettings{}, nil
	}
	return read(ctx)
}

func normalizedModel(name string) string {
	name = strings.TrimSpace(name)
	if strings.EqualFold(name, acpclient.DefaultModel) {
		return ""
	}
	return name
}
