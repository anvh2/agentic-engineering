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
	"strings"
	"sync"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	model "github.com/anvh2/agentic-engineering/app/internal/models/chat"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
)

const nativePromptLimit = 256 << 10

type Result struct {
	Output                 string                          `json:"output"`
	Error                  string                          `json:"error"`
	Usage                  *TokenUsage                     `json:"usage,omitempty"`
	RunID                  string                          `json:"runId,omitempty"`
	EstimatedContextTokens int64                           `json:"estimatedContextTokens,omitempty"`
	KnowledgeEvents        []knowledge.KnowledgeTraceEvent `json:"knowledgeEvents,omitempty"`
	SessionID              string                          `json:"sessionId,omitempty"`
	SessionReused          bool                            `json:"sessionReused,omitempty"`
	SessionResumed         bool                            `json:"sessionResumed,omitempty"`
	Commands               []acpclient.Command             `json:"commands"`
	ACPUsage               *acpclient.Usage                `json:"acpUsage,omitempty"`
	ACPContext             *acpclient.ContextUsage         `json:"acpContext,omitempty"`
	// scope identifies the configuration a native session was created for.
	scope string
	// harness is the harness that answered, Claude or Codex.
	harness string
}

type ACP interface {
	Run(context.Context, acpclient.Prompt, func(acpclient.Update), func(acpclient.Start)) (acpclient.Result, error)
	Close() error
}

type Config struct {
	Timeout  time.Duration
	CacheDir string
	Legacy   bool
}

type Events struct {
	Chat      func(name, kind, body string)
	Knowledge func(knowledge.KnowledgeTraceEvent)
}

// RolePreferences reads the owner's explicit skill exclusions for a role and
// harness (CLAUDE or CODEX): the store Working turns read.
type RolePreferences func(ctx context.Context, role, harness string) ([]string, error)

type Service struct {
	log logr.Logger
	cfg Config
	acp ACP

	mu          sync.Mutex
	history     History
	preferences RolePreferences
	active      map[string]context.CancelFunc
	closed      bool
	runs        sync.WaitGroup
}

func New(cfg Config, logger logr.Logger, pool ACP) *Service {
	return &Service{log: logger, cfg: cfg, acp: pool, active: make(map[string]context.CancelFunc)}
}

func (h *Service) removeTemporaryDirectory(path string) {
	if err := os.RemoveAll(path); err != nil {
		h.log.Error(err, "remove temporary console directory", "path", path)
	}
}

func consoleTarget(ctx context.Context, name, path, dir string) (string, string, error) {
	if name != "Claude" && name != "Codex" {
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
	if status.State != "Connected" {
		return "", "", fmt.Errorf("%w: native CLI is %s", erp.HarnessLoginUnverified, status.State)
	}
	return status.Path, dir, nil
}

type Prompt struct {
	Harness    string
	BinaryPath string
	Directory  string
	Text       string
}

func (h *Service) RunPrompt(ctx context.Context, req Prompt, events Events) Result {
	ctx, finish, err := h.beginRun(ctx, req.Harness)
	if err != nil {
		return Result{Error: err.Error()}
	}
	defer finish()
	if strings.TrimSpace(req.Text) == "" || len(req.Text) > nativePromptLimit {
		return Result{Error: "prompt is empty or too long"}
	}
	key := model.Key{Harness: req.Harness}
	// Console prompts are independent, so they carry no earlier conversation.
	return h.recorded(ctx, key, req.Harness, req.Text, events, func(events Events, _ model.Conversation) Result {
		params := runParams{Prompt: req, conversation: "console"}
		return h.runPrompt(ctx, params, events.Chat)
	})
}

func (h *Service) beginRun(ctx context.Context, name string) (context.Context, func(), error) {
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

// nativeArgs keeps chat turns read-only. Issue execution, which writes to
// worktrees, runs through service/issues.
func nativeArgs(name, model string, standalone bool) []string {
	var args []string
	if name == "Claude" {
		args = []string{"-p", "--tools", "Read,Grep,Glob", "--output-format", "stream-json", "--verbose", "--include-partial-messages"}
	} else {
		args = []string{"exec", "--sandbox", "read-only", "--json"}
		if standalone {
			args = append(args, "--skip-git-repo-check")
		}
		args = append(args, "-")
	}
	if model != "" && model != "Default" {
		args = append([]string{args[0], "--model", model}, args[1:]...)
	}
	return args
}

// sessionReport is the part of a result kept for the conversation.
type sessionReport struct {
	SessionID string `json:"sessionId"`
	// Scope guards a resume: the harness, directory, knowledge and role must
	// still be the ones the session was created for.
	Scope      string                  `json:"scope,omitempty"`
	Commands   []acpclient.Command     `json:"commands"`
	ACPUsage   *acpclient.Usage        `json:"acpUsage,omitempty"`
	ACPContext *acpclient.ContextUsage `json:"acpContext,omitempty"`
}

type runParams struct {
	Prompt
	launch       agent.LaunchConfig
	model        string
	knowledgeDir string
	conversation string
	followUp     string
	resume       string
	onStart      func(acpclient.Start)
}

// runPrompt runs one prompt and names the harness that answered it.
func (h *Service) runPrompt(ctx context.Context, req runParams, emit func(string, string, string)) Result {
	result := h.runHarness(ctx, req, emit)
	result.harness = req.Harness
	return result
}

func (h *Service) runHarness(ctx context.Context, req runParams, emit func(string, string, string)) Result {
	name, path, dir, prompt := req.Harness, req.BinaryPath, req.Directory, req.Text
	model, knowledgeDir := req.model, req.knowledgeDir
	if strings.TrimSpace(prompt) == "" || len(prompt) > nativePromptLimit {
		return Result{Error: "prompt is empty or too long"}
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
	if !h.cfg.Legacy {
		acpPrompt := acpclient.Prompt{
			Harness:         name,
			NativePath:      path,
			Directory:       dir,
			Text:            prompt,
			Conversation:    req.conversation,
			FollowUp:        req.followUp,
			ResumeSessionID: req.resume,
			Model:           model,
			Launch:          req.launch,
		}
		return h.runACP(ctx, acpPrompt, stream, req.onStart)
	}

	args := nativeArgs(name, model, standalone)
	if name == "Claude" && knowledgeDir != "" && !standalone {
		args = append(args, "--add-dir", knowledgeDir)
	}
	if overrides := req.launch.Native().SkillOverrides; len(overrides) > 0 {
		settings, err := json.Marshal(map[string]any{"skillOverrides": overrides})
		if err != nil {
			return h.failure(err, "encode the role's launch settings")
		}
		args = append(args, "--settings", string(settings))
	}
	process := agent.ProcessSpec{
		Path:   path,
		Args:   args,
		Env:    agent.CleanEnv(map[string]string{"PATH": filepath.Dir(path) + string(os.PathListSeparator) + agent.ResolvedPATH()}),
		Dir:    dir,
		Stdin:  []byte(prompt),
		OnLine: stream.line,
		OnStart: func() {
			if req.onStart != nil {
				req.onStart(acpclient.Start{})
			}
		},
	}
	finished, err := agent.RunProcess(ctx, process)
	result := Result{Output: stream.answer.String(), Usage: stream.usage}
	if ctx.Err() != nil {
		result.Error = "prompt cancelled or timed out"
	} else if err != nil || finished.ExitCode != 0 {
		result.Error = "native CLI failed; use Terminal for diagnostics and approvals"
		h.log.Error(errors.Join(err, fmt.Errorf("exit code %d", finished.ExitCode)), "native chat process failed", "harness", name)
	}
	return result
}

func (h *Service) runACP(ctx context.Context, req acpclient.Prompt, stream *chatStream, onStart func(acpclient.Start)) Result {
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
	outcome, err := h.acp.Run(ctx, req, updates, started)
	result := Result{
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
		// Model failures name the model and the choices on offer, never
		// provider text, and are never answered by another model.
		h.log.Error(errors.New("ACP model selection failed"), "select ACP model", "harness", req.Harness, "reason", modelErr.Err.Error())
		result.Error = "Model selection failed: " + modelErr.Error() + ". Choose another model or Default in the agent settings."
	} else if adapterErr, ok := acpadapter.As(err); ok {
		// Adapter failures are classified, so the message says what to do.
		h.log.Error(errors.New("ACP adapter unavailable"), "run ACP prompt", "harness", req.Harness, "kind", adapterErr.Kind)
		result.Error = adapterErr.Public() + ". " + adapterErr.Advice()
	} else if err != nil {
		// The adapter may return provider messages containing private data.
		h.log.Error(errors.New("ACP request failed"), "run ACP prompt", "harness", req.Harness, "error_type", fmt.Sprintf("%T", err))
		result.Error = "ACP request failed; verify the native login and adapter installation"
	} else if outcome.StopReason != "end_turn" {
		result.Error = "ACP stopped: " + outcome.StopReason
	}
	return result
}

// failure tells the owner which operation failed, and why when the error names
// a public reason. Any other cause stays in the application log.
func (h *Service) failure(err error, operation string) Result {
	h.log.Error(err, "chat operation failed", "operation", operation)
	if reason := erp.Public(err); reason != erp.Internal {
		return Result{Error: "Unable to " + operation + ": " + reason.Error()}
	}
	return Result{Error: "Unable to " + operation}
}

func (h *Service) StopPrompt(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if cancel := h.active[name]; cancel != nil {
		cancel()
	}
}

func (h *Service) Close() error {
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

func (h *Service) OpenTerminal(ctx context.Context, name, path, dir string) error {
	// The terminal runs the harness itself, outside every adapter.
	if err := agent.NativeLaunchAllowed(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, h.cfg.Timeout)
	defer cancel()
	path, dir, err := consoleTarget(ctx, name, path, dir)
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

type AgentPrompt struct {
	Harness    string
	BinaryPath string
	Model      string
	ProjectID  string // empty outside any project
	Author     string // the agent's display name
	Knowledge  knowledge.KnowledgeContextRequest
	Text       string
}

func (h *Service) RunAgentPrompt(ctx context.Context, req AgentPrompt, events Events) Result {
	ctx, finish, err := h.beginRun(ctx, req.Harness)
	if err != nil {
		return Result{Error: err.Error()}
	}
	defer finish()
	if strings.TrimSpace(req.Text) == "" || len(req.Text) > nativePromptLimit {
		return Result{Error: "prompt is empty or too long"}
	}
	key := model.Key{AgentID: req.Knowledge.AgentID, ProjectID: req.ProjectID}
	// The native session is scoped the same way as the stored conversation.
	scope := req.ProjectID
	if scope == "" {
		scope = "all"
	}
	identity, err := json.Marshal([]string{scope, req.Knowledge.AgentID})
	if err != nil {
		return h.failure(err, "identify the conversation")
	}
	return h.recorded(ctx, key, req.Author, req.Text, events, func(events Events, earlier model.Conversation) Result {
		return h.runAgentPrompt(ctx, req, string(identity), earlier, events)
	})
}

func (h *Service) runAgentPrompt(ctx context.Context, req AgentPrompt, conversationKey string, earlier model.Conversation, events Events) Result {
	name, path, modelName, request, prompt := req.Harness, req.BinaryPath, req.Model, req.Knowledge, req.Text
	launch, err := h.launch(ctx, name, request.Role)
	if errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		h.log.Error(err, "refuse chat prompt", "harness", name)
		return Result{Error: "This role has skill exclusions that " + name + " cannot enforce. Remove them in the role's native capabilities, or chat through Claude."}
	} else if err != nil {
		return h.failure(err, "resolve the role's launch configuration")
	}
	selected, err := knowledge.BuildKnowledgeContext(ctx, request)
	if err != nil {
		return h.failure(err, "load engineering knowledge")
	}
	if selected.Directory != "" {
		defer h.removeTemporaryDirectory(selected.Directory)
	}
	runID := fmt.Sprintf("%d", time.Now().UnixNano())
	record := func(event knowledge.KnowledgeTraceEvent) {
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
	// Only a new native session receives this text; a live one already remembers.
	memory, remembered := recap(earlier.Messages, req.Author)
	if memory != "" {
		contextText.WriteString("\n" + memory)
	}
	contextText.WriteString("\n--- User request ---\n" + prompt)

	if selected.Directory == "" {
		selected.Directory, err = os.MkdirTemp("", "ae-knowledge-run-*")
		if err != nil {
			return h.failure(err, "create a temporary knowledge directory")
		}
		defer h.removeTemporaryDirectory(selected.Directory)
	}
	// Stable workspace for a chat without a selected repository. Temporary
	// knowledge files remain scoped to each individual turn.
	if conversationKey != "" && strings.TrimSpace(request.RepositoryDir) == "" {
		digest := sha256.Sum256([]byte(name + "\x00" + conversationKey))
		request.RepositoryDir = filepath.Join(h.cfg.CacheDir, "acp-chat", fmt.Sprintf("%x", digest[:12]))
		if mkdirErr := os.MkdirAll(request.RepositoryDir, 0700); mkdirErr != nil {
			return h.failure(mkdirErr, "create a conversation directory")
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
	// Rotate the ACP session when the pack, bootstrap rules, role or assigned
	// documents or the configured model change. Task text and temporary file paths are excluded.
	if conversationKey != "" {
		languages := append([]string(nil), request.Languages...)
		assigned := append([]string(nil), request.Assigned...)
		sort.Strings(languages)
		sort.Strings(assigned)
		parts := []string{request.Root, request.AgentID, request.Role, selected.PackID, selected.Version, selected.Revision, selected.Bootstrap, strings.Join(languages, ","), strings.Join(assigned, ","), "model:" + normalizedModel(modelName)}
		// A session keeps the skills it was created with. Native defaults add
		// nothing, so conversations from before overrides keep their sessions.
		if fingerprint := launch.Fingerprint(); fingerprint != agent.LaunchNative {
			parts = append(parts, "launch:"+fingerprint)
		}
		identity := strings.Join(parts, "\x00")
		fingerprint := sha256.Sum256([]byte(identity))
		conversationKey += fmt.Sprintf(":%x", fingerprint[:])
	}
	// Memory belongs to the harness: a new adapter continues the stored native
	// session, and the recap above is only for when that is not possible. The
	// session must have been created for this same configuration.
	scopeDigest := sha256.Sum256([]byte(name + "\x00" + request.RepositoryDir + "\x00" + conversationKey))
	scope := fmt.Sprintf("%x", scopeDigest[:16])
	var previous sessionReport
	resume := ""
	if err := json.Unmarshal(earlier.LastSession, &previous); err == nil && previous.Scope == scope {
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
		record(knowledge.KnowledgeTraceEvent{Kind: "execution.started"})
	}
	params := runParams{
		Prompt: Prompt{
			Harness:    name,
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
	if result.Usage != nil {
		record(knowledge.KnowledgeTraceEvent{
			Kind:             "usage.reported",
			InputTokens:      result.Usage.InputTokens,
			OutputTokens:     result.Usage.OutputTokens,
			CacheReadTokens:  result.Usage.CacheReadTokens,
			CacheWriteTokens: result.Usage.CacheWriteTokens,
		})
	}
	outcome := "execution.completed"
	if result.Error != "" {
		outcome = "execution.failed"
	}
	record(knowledge.KnowledgeTraceEvent{Kind: outcome})
	result.KnowledgeEvents = selected.Events
	return result
}

// launch resolves an agent's effective launch configuration as a Working turn
// does, from the same role preferences and agent.ResolveLaunch. Chat uses the
// NATIVE profile: LEAN changes only the collaboration tools, which Chat does
// not load. An exclusion the harness cannot enforce is an error.
func (h *Service) launch(ctx context.Context, harness, role string) (agent.LaunchConfig, error) {
	kind := agent.Claude
	if harness == "Codex" {
		kind = agent.Codex
	}
	h.mu.Lock()
	read := h.preferences
	h.mu.Unlock()
	var preferences agent.LaunchPreferences
	if read != nil {
		excluded, err := read(ctx, role, string(kind))
		if err != nil {
			return agent.LaunchConfig{}, fmt.Errorf("read role launch preferences: %w", err)
		}
		preferences.ExcludedSkills = excluded
	}
	return agent.ResolveLaunch(kind, false, preferences)
}

// normalizedModel makes an empty model and Default the same configuration.
func normalizedModel(model string) string {
	model = strings.TrimSpace(model)
	if strings.EqualFold(model, acpclient.DefaultModel) {
		return ""
	}
	return model
}
