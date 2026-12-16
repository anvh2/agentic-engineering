package chat

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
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
	Close() error
}

type Config struct {
	Timeout  time.Duration
	CacheDir string
}

type Service interface {
	UseHistory(store Store)
	UsePreferences(read RolePreferences)
	RunPrompt(ctx context.Context, req api.ChatPrompt, events api.ChatEvents) api.ChatResult
	RunAgentPrompt(ctx context.Context, req api.ChatAgentPrompt, events api.ChatEvents) api.ChatResult
	StopPrompt(harness models.Harness)
	AnswerPermission(harness models.Harness, id string, allow bool) error
	OpenTerminal(ctx context.Context, harness models.Harness, path, dir string) error
	Conversation(ctx context.Context, key api.ChatKey) (api.ChatConversation, error)
	Note(ctx context.Context, key api.ChatKey, prompt, reply string) error
	ChooseRepository(ctx context.Context, key api.ChatKey, directory string) error
	Usage(ctx context.Context) (api.ChatUsageSummary, error)
	Close() error
}

type Store interface {
	Conversation(ctx context.Context, kind models.ConversationType, refID string, projectID *int64) (models.Conversation, error)
	EnsureConversation(ctx context.Context, conversation models.Conversation) (models.Conversation, error)
	SaveConversationMetadata(ctx context.Context, id int64, metadata models.ConversationMetadata) error
	ChatMessages(ctx context.Context, conversationID int64, limit int) ([]models.Message, error)
	AppendChatMessages(ctx context.Context, conversationID int64, entries []api.ChatEntry) error
	ChatUsage(ctx context.Context) ([]api.ChatUsageRow, int64, error)
	LastSessionCost(ctx context.Context, conversationID int64) (int64, error)
}

type RolePreferences func(ctx context.Context, role string, harness models.Harness) ([]string, error)

type service struct {
	log       logr.Logger
	cfg       Config
	acp       ACP
	knowledge knowledgeapi.Loader

	metadataMu  sync.Mutex
	mu          sync.Mutex
	history     Store
	preferences RolePreferences
	active      map[models.Harness]context.CancelFunc
	closed      bool
	runs        sync.WaitGroup

	permissionMu  sync.Mutex
	permissions   map[permissionKey]chan acpclient.PermissionDecision
	permissionSeq atomic.Uint64
}

func New(cfg Config, logger logr.Logger, pool ACP, load knowledgeapi.Loader) Service {
	return &service{
		log:       logger,
		cfg:       cfg,
		acp:       pool,
		knowledge: load,
		active:    map[models.Harness]context.CancelFunc{},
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
	ctx, finish, err := h.beginRun(ctx, req.Harness)
	if err != nil {
		return api.ChatResult{Error: err.Error()}
	}
	defer finish()
	if strings.TrimSpace(req.Text) == "" || len(req.Text) > nativePromptLimit {
		return api.ChatResult{Error: "prompt is empty or too long"}
	}
	key := api.ChatKey{Harness: req.Harness}
	return h.recorded(ctx, key, agent.Kind(req.Harness).Label(), req.Text, events, func(events api.ChatEvents, _ api.ChatConversation) runResult {
		params := runParams{ChatPrompt: req, conversation: "console"}
		return h.runPrompt(ctx, params, events.Chat)
	})
}

func (h *service) beginRun(ctx context.Context, name models.Harness) (context.Context, func(), error) {
	ctx, cancel := context.WithTimeout(ctx, h.cfg.Timeout)
	h.mu.Lock()
	if h.closed || h.active[name] != nil {
		h.mu.Unlock()
		cancel()
		return nil, nil, errors.New("chat is closed or harness already running")
	}
	h.active[name] = cancel
	h.runs.Add(1)
	h.mu.Unlock()
	end := func() {
		cancel()
		h.mu.Lock()
		delete(h.active, name)
		h.mu.Unlock()
		h.runs.Done()
	}
	return ctx, end, nil
}

type runParams struct {
	api.ChatPrompt
	launch       agent.LaunchConfig
	model        string
	knowledgeDir string
	conversation string
	followUp     string
	resume       string
	onStart      func(acpclient.Start)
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
	}
	return h.runACP(ctx, acpPrompt, stream, req.onStart)
}

func (h *service) runACP(ctx context.Context, req acpclient.Prompt, stream *chatStream, onStart func(acpclient.Start)) api.ChatResult {
	stream.activity("Connecting to " + req.Harness + " ACP…")
	updates := func(update acpclient.Update) {
		stream.text(update.Text)
		stream.tool(update.ToolID, update.Label, update.Status, "")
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
	req.Approve = h.approver(ctx, req.Harness, stream)
	outcome, err := h.acp.Run(ctx, req, updates, started)
	result := api.ChatResult{
		Output:         stream.answer.String(),
		SessionID:      outcome.SessionID,
		SessionReused:  outcome.SessionReused,
		SessionResumed: outcome.SessionResumed,
		Commands:       outcome.Commands,
		ACPUsage:       outcome.Usage,
		ACPContext:     outcome.Context,
	}
	if ctx.Err() != nil {
		result.Error = "ACP prompt cancelled or timed out"
	} else if errors.Is(err, acpclient.ErrCommandUnavailable) {
		result.Error = "Command unavailable in current ACP session"
	} else if modelErr := (*acpclient.ModelError)(nil); errors.As(err, &modelErr) {
		h.log.Error(errors.New("ACP model selection failed"), "select ACP model", "harness", req.Harness, "reason", modelErr.Err.Error())
		result.Error = "Model selection failed: " + modelErr.Error() + ". Choose another model or Default in the agent settings."
	} else if adapterErr, ok := acpadapter.As(err); ok {
		h.log.Error(errors.New("ACP adapter unavailable"), "run ACP prompt", "harness", req.Harness, "kind", adapterErr.Kind)
		result.Error = adapterErr.Public() + ". " + adapterErr.Advice()
	} else if outcome.PermissionBlocked && (err != nil || outcome.StopReason != "end_turn") {
		result.Error = "Stopped: " + req.Harness + " asked for permission and it was not granted, so it ended the turn. Send the request again and choose Allow once to let it continue."
	} else if err != nil {
		h.log.Error(errors.New("ACP request failed"), "run ACP prompt", "harness", req.Harness, "error_type", fmt.Sprintf("%T", err))
		result.Error = "ACP request failed; verify the native login and adapter installation"
	} else if outcome.StopReason == "cancelled" {
		result.Error = "ACP stopped: cancelled. The adapter did not report why. Check the harness diagnostics before retrying."
	} else if outcome.StopReason != "end_turn" {
		result.Error = "ACP stopped: " + outcome.StopReason
	}
	return result
}

func (h *service) failure(err error, operation string) api.ChatResult {
	h.log.Error(err, "chat operation failed", "operation", operation)
	if reason := erp.Public(err); reason != erp.Internal {
		return api.ChatResult{Error: "Unable to " + operation + ": " + reason.Error()}
	}
	return api.ChatResult{Error: "Unable to " + operation}
}

func (h *service) StopPrompt(name models.Harness) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if cancel := h.active[name]; cancel != nil {
		cancel()
	}
}

func (h *service) Close() error {
	h.mu.Lock()
	h.closed = true
	for _, cancel := range h.active {
		cancel()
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
	ctx, finish, err := h.beginRun(ctx, req.Harness)
	if err != nil {
		return api.ChatResult{Error: err.Error()}
	}
	defer finish()
	if strings.TrimSpace(req.Text) == "" || len(req.Text) > nativePromptLimit {
		return api.ChatResult{Error: "prompt is empty or too long"}
	}
	key := api.ChatKey{AgentID: req.AgentID, ProjectID: req.ProjectID}
	scope := "all"
	if req.ProjectID != 0 {
		scope = strconv.FormatInt(req.ProjectID, 10)
	}
	req.Knowledge.AgentID = strconv.FormatInt(req.AgentID, 10)
	identity, err := json.Marshal([]string{scope, req.Knowledge.AgentID})
	if err != nil {
		return h.failure(err, "identify the conversation")
	}
	return h.recorded(ctx, key, req.Author, req.Text, events, func(events api.ChatEvents, earlier api.ChatConversation) runResult {
		return h.runAgentPrompt(ctx, req, string(identity), earlier, events)
	})
}

func (h *service) runAgentPrompt(ctx context.Context, req api.ChatAgentPrompt, conversationKey string, earlier api.ChatConversation, events api.ChatEvents) runResult {
	name, path, modelName, request, prompt := string(req.Harness), req.BinaryPath, req.Model, req.Knowledge, req.Text
	launch, err := h.launch(ctx, req.Harness, request.Role)
	if errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		h.log.Error(err, "refuse chat prompt", "harness", name)
		return runResult{
			ChatResult: api.ChatResult{
				Error: "This role has skill exclusions that " + agent.Kind(name).Label() + " cannot enforce. Remove them in the role's native capabilities, or chat through Claude.",
			},
		}
	} else if err != nil {
		return runResult{ChatResult: h.failure(err, "resolve the role's launch configuration")}
	}
	selected, err := h.knowledge(ctx, request)
	if err != nil {
		return runResult{ChatResult: h.failure(err, "load engineering knowledge")}
	}
	if selected.Directory != "" {
		defer h.removeTemporaryDirectory(selected.Directory)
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

	var contextText strings.Builder
	fmt.Fprintf(&contextText, "Knowledge pack: %s; version: %s; pack status: %s; source revision: %s\n", selected.PackID, selected.Version, selected.Status, selected.Revision)
	contextText.WriteString("Role: " + request.Role + "\n")
	contextText.WriteString("Document status 'draft' means provisional guidance, not owner-approved or runtime authorization.\n")
	contextText.WriteString("The following bootstrap context applies to this execution:\n")
	contextText.WriteString(selected.Bootstrap)
	if selected.Directory != "" {
		contextText.WriteString("\nOn-demand directory: " + selected.Directory + "\n")
		contextText.WriteString("Available document IDs, titles, kinds, descriptions and paths:\n" + selected.Index)
		contextText.WriteString("Read these local files only when relevant; their contents were not injected into the prompt.\n")
	}
	memory, remembered := recap(earlier.Messages, req.Author)
	if memory != "" {
		contextText.WriteString("\n" + memory)
	}
	contextText.WriteString("\n--- User request ---\n" + prompt)

	if selected.Directory == "" {
		selected.Directory, err = os.MkdirTemp("", "ae-knowledge-run-*")
		if err != nil {
			return runResult{ChatResult: h.failure(err, "create a temporary knowledge directory")}
		}
		defer h.removeTemporaryDirectory(selected.Directory)
	}
	if conversationKey != "" && strings.TrimSpace(request.RepositoryDir) == "" {
		digest := sha256.Sum256([]byte(name + "\x00" + conversationKey))
		request.RepositoryDir = filepath.Join(h.cfg.CacheDir, "acp-chat", fmt.Sprintf("%x", digest[:12]))
		if mkdirErr := os.MkdirAll(request.RepositoryDir, 0700); mkdirErr != nil {
			return runResult{ChatResult: h.failure(mkdirErr, "create a conversation directory")}
		}
	}
	var followUp strings.Builder
	if selected.Directory != "" {
		fmt.Fprintf(&followUp, "Current on-demand directory: %s\nAvailable document IDs and paths:\n%s\nPrevious temporary paths may have expired.\n", selected.Directory, selected.Index)
	}
	followUp.WriteString("--- User request ---\n" + prompt)
	if strings.HasPrefix(strings.TrimSpace(prompt), "/") {
		followUp.Reset()
		followUp.WriteString(strings.TrimSpace(prompt))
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
				events.Chat(name, "activity", fmt.Sprintf("Restored %d earlier messages (about %d tokens)", remembered, (len(memory)+3)/4))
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
		launch:       launch,
		model:        modelName,
		knowledgeDir: selected.Directory,
		onStart:      started,
		conversation: conversationKey,
		followUp:     followUp.String(),
		resume:       resume,
	}
	result := h.runPrompt(ctx, params, events.Chat)
	result.scope = scope
	result.RunID = runID
	estimate := contextText.Len()
	if result.SessionReused || result.SessionResumed {
		estimate = followUp.Len()
	}
	result.EstimatedContextTokens = int64((estimate + 3) / 4)
	outcome := "execution.completed"
	if result.Error != "" {
		outcome = "execution.failed"
	}
	record(knowledgeapi.KnowledgeTraceEvent{Kind: outcome})
	result.KnowledgeEvents = selected.Events
	return result
}

func (h *service) launch(ctx context.Context, harness models.Harness, role string) (agent.LaunchConfig, error) {
	kind := agent.Claude
	if harness == models.HarnessCodex {
		kind = agent.Codex
	}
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
	return agent.ResolveLaunch(kind, false, preferences)
}

func normalizedModel(name string) string {
	name = strings.TrimSpace(name)
	if strings.EqualFold(name, acpclient.DefaultModel) {
		return ""
	}
	return name
}
