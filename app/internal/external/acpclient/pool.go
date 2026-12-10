package acpclient

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/acp-go-sdk"
	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// ACP sessions are process-local. Each conversation keeps its adapter process,
// connection, and ACP session alive between prompts, bounded by an idle TTL.
type Pool struct {
	mu          sync.Mutex
	sessions    map[string]*acpChatSession
	owned       map[*acpChatSession]struct{}
	idleTimeout time.Duration
	starting    map[string]bool
	closed      bool
	closeOnce   sync.Once
	closeErr    error
	pending     sync.WaitGroup // every in-flight startup is joined on shutdown
	runs        sync.WaitGroup // every acquired session call is joined on shutdown
	timers      sync.WaitGroup // every started or stopped idle callback is joined
	log         logr.Logger
	resolver    Resolver
}

// Resolver finds the adapter command for a harness and its native CLI. The
// application installs a managed one; without it the pool looks for the
// adapter on PATH, which is for development only.
type Resolver interface {
	Resolve(ctx context.Context, harness, cliPath string) (acpadapter.Launch, error)
}

// SetResolver replaces how adapters are located. Call it before the first Run.
func (p *Pool) SetResolver(r Resolver) { p.resolver = r }

// adapterLaunch is a resolved adapter command.
type adapterLaunch struct {
	Executable string
	Args       []string
	Env        map[string]string
	SearchPath string
}

func (p *Pool) resolveAdapter(ctx context.Context, name, nativePath string) (adapterLaunch, error) {
	if p.resolver == nil {
		executable, searchPath, err := findACPAdapter(name, nativePath)
		return adapterLaunch{Executable: executable, SearchPath: searchPath}, err
	}
	launch, err := p.resolver.Resolve(ctx, name, nativePath)
	if err != nil {
		return adapterLaunch{}, err
	}
	return adapterLaunch{Executable: launch.Executable, Args: launch.Args, Env: launch.Env,
		SearchPath: filepath.Dir(nativePath) + string(os.PathListSeparator) + agent.ResolvedPATH()}, nil
}

type acpChatSession struct {
	// resumed and resumeErr describe how this adapter's session started.
	resumed   bool
	resumeErr error
	conn      *acp.ClientSideConnection
	client    *desktopACPClient
	id        acp.SessionId
	busy      bool
	timer     *time.Timer
	shutdown  func() error
	once      sync.Once
	closeErr  error
}

func (s *acpChatSession) close() error {
	s.once.Do(func() {
		if s.shutdown != nil {
			s.closeErr = s.shutdown()
		}
	})
	return s.closeErr
}

// New creates a process-local pool with a configured session idle limit.
func New(idleTimeout time.Duration, logger logr.Logger) *Pool {
	return &Pool{idleTimeout: idleTimeout, log: logger}
}

func acpPoolKey(name, adapterPath, directory, conversationKey, model string) string {
	if conversationKey == "" {
		return ""
	}
	if !explicitModel(model) {
		model = ""
	}
	return strings.Join([]string{name, adapterPath, filepath.Clean(directory), conversationKey, strings.ToLower(strings.TrimSpace(model))}, "\x00")
}

func findACPAdapter(name, nativePath string) (string, string, error) {
	binary := "claude-agent-acp"
	if name == "Codex" {
		binary = "codex-acp"
	}
	searchPath := filepath.Dir(nativePath) + string(os.PathListSeparator) + agent.ResolvedPATH()
	for _, base := range filepath.SplitList(searchPath) {
		candidate := filepath.Join(base, binary)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return candidate, searchPath, nil
		}
	}
	return "", "", acpadapter.NewError(name, acpadapter.KindNotInstalled, fmt.Errorf("%s was not found on PATH", binary))
}

func startConfiguredACPSession(ctx context.Context, launch adapterLaunch, name, nativePath, directory, resumeID, model string, meta map[string]any, codex *agent.CodexTelemetryTarget, telemetry ...*agent.ClaudeTelemetry) (_ *acpChatSession, err error) {
	if err := agent.NativeLaunchAllowed(); err != nil {
		return nil, err
	}
	cmd := exec.Command(launch.Executable, launch.Args...)
	cmd.Dir = directory
	env, err := claudeProcessEnvironment(name, launch.SearchPath, telemetry...)
	if err != nil {
		return nil, err
	}
	// The adapter reuses the user's own CLI. Codex telemetry may replace
	// CODEX_PATH with its launcher below.
	for key, value := range launch.Env {
		env[key] = value
	}
	lease, cleanup, err := configureLeasedCodexProcess(name, nativePath, env, codex)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, cleanup())
		}
	}()
	if lease != nil {
		cmd.ExtraFiles = append(cmd.ExtraFiles, lease)
	}
	cmd.Env = agent.CleanEnv(env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, errors.Join(err, closeACPStream(stdin, "stdin"))
	}
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(acpadapter.NewError(name, acpadapter.KindStart, err), closeACPStream(stdin, "stdin"), closeACPStream(stdout, "stdout"))
	}
	tree := agent.TrackProcess(cmd.Process.Pid)
	session := &acpChatSession{client: &desktopACPClient{}}
	session.shutdown = func() error {
		var closeErr error
		killed := false
		tree.Remember()
		if err := agent.KillTree(cmd.Process.Pid); err != nil {
			if !errors.Is(err, syscall.EPERM) { // it had already exited
				closeErr = errors.Join(closeErr, fmt.Errorf("kill ACP adapter: %w", err))
			}
		} else {
			killed = true
		}
		closeErr = errors.Join(closeErr, closeACPStream(stdin, "stdin"))
		closeErr = errors.Join(closeErr, closeACPStream(stdout, "stdout"))
		if err := cmd.Wait(); err != nil {
			var exitErr *exec.ExitError
			if !killed || !errors.As(err, &exitErr) {
				closeErr = errors.Join(closeErr, fmt.Errorf("wait for ACP adapter: %w", err))
			}
		}
		tree.End()
		if session.conn != nil {
			<-session.conn.Done()
		}
		return errors.Join(closeErr, cleanup())
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, session.close())
		}
	}()
	session.conn = acp.NewClientSideConnection(session.client, stdin, stdout)
	init, err := session.conn.Initialize(ctx, acp.InitializeRequest{ProtocolVersion: acp.ProtocolVersionNumber})
	if err != nil {
		return nil, acpadapter.NewError(name, acpadapter.KindProtocol, fmt.Errorf("ACP initialize: %w", err))
	}
	if init.ProtocolVersion != acp.ProtocolVersionNumber {
		return nil, acpadapter.NewError(name, acpadapter.KindProtocol, errors.New("unsupported ACP protocol"))
	}
	if resumeID != "" && init.AgentCapabilities.SessionCapabilities.Resume != nil {
		request := acp.ResumeSessionRequest{
			SessionId:  acp.SessionId(resumeID),
			Cwd:        directory,
			McpServers: []acp.McpServer{},
			Meta:       meta,
		}
		if resumed, err := session.conn.ResumeSession(ctx, request); err == nil {
			selectErr := selectSessionModel(ctx, session.conn, name, request.SessionId, model, resumed.ConfigOptions)
			if selectErr == nil {
				session.id, session.resumed = request.SessionId, true
				return session, nil
			}
			if !errors.Is(selectErr, ErrModelSelectionUnavailable) {
				return nil, selectErr
			}
			// The resume reply carries no options, so the model cannot be
			// confirmed on this session. Start a new one, where it is verified.
			session.resumeErr = fmt.Errorf("ACP resume session: %w", selectErr)
		} else {
			// An expired or unknown session is not fatal: start a fresh one.
			session.resumeErr = fmt.Errorf("ACP resume session: %w", err)
		}
	}
	created, err := session.conn.NewSession(ctx, acp.NewSessionRequest{Cwd: directory, McpServers: []acp.McpServer{}, Meta: meta})
	if err != nil {
		return nil, fmt.Errorf("ACP new session: %w", err)
	}
	session.id = created.SessionId
	if err := selectSessionModel(ctx, session.conn, name, session.id, model, created.ConfigOptions); err != nil {
		return nil, err
	}
	return session, nil
}

func (p *Pool) acquireConfigured(ctx context.Context, key, name, nativePath, directory, resumeID, model string, meta map[string]any, codex *agent.CodexTelemetryTarget, telemetry ...*agent.ClaudeTelemetry) (*acpChatSession, bool, error) {
	var stale *acpChatSession
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, false, errors.New("ACP pool closed")
	}
	if key != "" {
		if p.starting[key] {
			p.mu.Unlock()
			return nil, false, errors.New("ACP conversation already starting")
		}
		if current := p.sessions[key]; current != nil {
			select {
			case <-current.conn.Done():
				delete(p.sessions, key)
				p.stopIdleTimerLocked(current)
				stale = current
			default:
				if current.busy {
					p.mu.Unlock()
					return nil, false, errors.New("ACP conversation already running")
				}
				p.stopIdleTimerLocked(current)
				current.busy = true
				p.runs.Add(1)
				p.mu.Unlock()
				return current, true, nil
			}
		}
		if p.starting == nil {
			p.starting = make(map[string]bool)
		}
		p.starting[key] = true
	}
	p.pending.Add(1)
	p.mu.Unlock()
	if stale != nil {
		p.closeIdleSession(stale, "close stale ACP session")
	}
	var session *acpChatSession
	launch, err := p.resolveAdapter(ctx, name, nativePath)
	if err == nil {
		session, err = startConfiguredACPSession(ctx, launch, name, nativePath, directory, resumeID, model, meta, codex, telemetry...)
	}
	p.mu.Lock()
	defer p.pending.Done()
	delete(p.starting, key)
	if err != nil {
		p.mu.Unlock()
		return nil, false, err
	}
	if p.closed {
		p.mu.Unlock()
		return nil, false, errors.Join(errors.New("ACP pool closed"), session.close())
	}
	if p.owned == nil {
		p.owned = make(map[*acpChatSession]struct{})
	}
	p.owned[session] = struct{}{}
	p.runs.Add(1)
	session.busy = true
	if key != "" {
		if p.sessions == nil {
			p.sessions = make(map[string]*acpChatSession)
		}
		p.sessions[key] = session
	}
	p.mu.Unlock()
	return session, false, nil
}

func (p *Pool) release(key string, session *acpChatSession, healthy bool) {
	defer p.runs.Done()
	if key == "" {
		p.closeIdleSession(session, "close one-shot ACP session")
		return
	}
	p.mu.Lock()
	if p.closed || p.sessions[key] != session {
		p.mu.Unlock()
		p.closeIdleSession(session, "close detached ACP session")
		return
	}
	if !healthy {
		delete(p.sessions, key)
		p.mu.Unlock()
		p.closeIdleSession(session, "close unhealthy ACP session")
		return
	}
	session.busy = false
	p.timers.Add(1)
	var timer *time.Timer
	timer = time.AfterFunc(p.idleTimeout, func() {
		defer p.timers.Done()
		p.mu.Lock()
		if p.sessions[key] != session || session.busy || session.timer != timer {
			p.mu.Unlock()
			return
		}
		delete(p.sessions, key)
		p.mu.Unlock()
		p.closeIdleSession(session, "expire idle ACP session")
	})
	session.timer = timer
	p.mu.Unlock()
}

func (p *Pool) Close() error {
	p.closeOnce.Do(func() { p.closeErr = p.close() })
	return p.closeErr
}

func (p *Pool) close() error {
	p.mu.Lock()
	p.closed = true
	sessions := p.sessions
	p.sessions = nil
	for _, session := range sessions {
		p.stopIdleTimerLocked(session)
	}
	owned := make(map[*acpChatSession]struct{}, len(p.owned)+len(sessions))
	for session := range p.owned {
		owned[session] = struct{}{}
	}
	for _, session := range sessions {
		owned[session] = struct{}{}
	}
	p.owned = nil
	p.mu.Unlock()
	var closeErr error
	for session := range owned {
		if err := session.close(); err != nil {
			closeErr = errors.Join(closeErr, err)
		}
	}
	// Startup goroutines have observed the closed flag and terminated their
	// newly spawned adapters before the pool can finish shutting down.
	p.pending.Wait()
	p.timers.Wait()
	p.runs.Wait()
	return closeErr
}

// stopIdleTimerLocked prevents new callback work, and accounts for callbacks
// that were prevented from starting. p.mu must be held.
func (p *Pool) stopIdleTimerLocked(session *acpChatSession) {
	if session.timer == nil {
		return
	}
	if session.timer.Stop() {
		p.timers.Done()
	}
	session.timer = nil
}

func (p *Pool) closeIdleSession(session *acpChatSession, message string) {
	p.mu.Lock()
	p.stopIdleTimerLocked(session)
	p.mu.Unlock()
	if err := session.close(); err != nil {
		p.log.Error(err, message)
	}
	p.mu.Lock()
	delete(p.owned, session)
	p.mu.Unlock()
}

func closeACPStream(stream interface{ Close() error }, name string) error {
	if err := stream.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return fmt.Errorf("close ACP %s: %w", name, err)
	}
	return nil
}

type Prompt struct {
	Harness      string
	NativePath   string
	Directory    string
	Text         string
	Conversation string
	FollowUp     string
	// ResumeSessionID asks a new adapter to continue this native session, which
	// then receives FollowUp instead of Text. Empty always starts fresh.
	ResumeSessionID string
	Model           string
	// Launch is the effective launch configuration of the agent's role,
	// resolved by agent.ResolveLaunch as for a Working turn. The zero value
	// inherits every native default.
	Launch         agent.LaunchConfig
	Telemetry      *agent.ClaudeTelemetry      `json:"-"`
	CodexTelemetry *agent.CodexTelemetryTarget `json:"-"`
}

// sessionMeta carries a launch's explicit overrides to the adapter.
// claude-agent-acp hands _meta.claudeCode.options.settings to Claude Code as
// its SDK settings (in the initialize request), so a Chat session gets the
// skillOverrides a Working turn passes with --settings; verified offline with
// adapter 0.115.0 and Claude Code 2.1.332. No verified Codex ACP equivalent
// exists: an override for another harness is refused, never dropped.
func sessionMeta(harness string, launch agent.LaunchConfig) (map[string]any, error) {
	overrides := launch.Native().SkillOverrides
	if len(launch.ExcludedSkills) == 0 {
		return nil, nil
	}
	if harness != "Claude" || len(overrides) == 0 {
		return nil, fmt.Errorf("%w: %s skill exclusions over ACP", agent.ErrLaunchOverrideUnsupported, harness)
	}
	settings := map[string]any{"skillOverrides": overrides}
	return map[string]any{"claudeCode": map[string]any{"options": map[string]any{"settings": settings}}}, nil
}

// Start says what the prompted session already knows.
type Start struct {
	Reused  bool // a live pooled session
	Resumed bool // an earlier native session continued by a new adapter
}

type Result struct {
	SessionID      string
	SessionReused  bool
	SessionResumed bool
	Commands       []acp.AvailableCommand
	Usage          *acp.Usage
	Context        *acp.SessionUsageUpdate
	StopReason     string
}

var ErrCommandUnavailable = errors.New("command unavailable in current ACP session")

// acquireCommandSession never starts or resumes an adapter to execute a command.
// Only an idle, live session advertising the command may be acquired.
func (p *Pool) acquireCommandSession(key, command string) (*acpChatSession, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || key == "" || p.starting[key] {
		return nil, ErrCommandUnavailable
	}
	session := p.sessions[key]
	if session == nil || session.busy {
		return nil, ErrCommandUnavailable
	}
	select {
	case <-session.conn.Done():
		return nil, ErrCommandUnavailable
	default:
	}
	if !session.client.supports(command) {
		return nil, ErrCommandUnavailable
	}
	p.stopIdleTimerLocked(session)
	session.busy = true
	p.runs.Add(1)
	return session, nil
}

// cancelGrace is how long a cancelled prompt may take to return before its
// adapter is ended.
const cancelGrace = 2 * time.Second

// prompt sends one prompt and waits for its response. The protocol library
// writes without observing ctx, so an adapter that does not read its input
// would hold a cancelled prompt. A cancelled session is never reused, so it is
// closed here instead, which releases the write.
func (s *acpChatSession) prompt(ctx context.Context, text string) (acp.PromptResponse, error) {
	returned := make(chan struct{})
	defer close(returned)
	stop := context.AfterFunc(ctx, func() {
		select {
		case <-returned:
		case <-time.After(cancelGrace):
			_ = s.close() // release reports the same error
		}
	})
	defer stop()
	return s.conn.Prompt(ctx, acp.PromptRequest{
		SessionId: s.id,
		Prompt:    []acp.ContentBlock{acp.TextBlock(text)},
	})
}

func (p *Pool) Run(ctx context.Context, req Prompt, emit func(Update), onStart func(Start)) (Result, error) {
	meta, err := sessionMeta(req.Harness, req.Launch)
	if err != nil {
		return Result{}, err
	}
	key := acpPoolKey(req.Harness, req.NativePath, req.Directory, req.Conversation, req.Model)
	if key != "" {
		// A live session keeps the skills it was created with.
		key += "\x00launch:" + req.Launch.Fingerprint()
	}
	if req.Telemetry != nil {
		if _, err := claudeProcessEnvironment(req.Harness, "", req.Telemetry); err != nil {
			return Result{}, err
		}
		if key != "" {
			// Never reuse a process configured for another export destination.
			digest := sha256.Sum256([]byte(req.Telemetry.Endpoint + "\x00" + req.Telemetry.Token))
			key = fmt.Sprintf("%s\x00otel:%x", key, digest)
		}
	}
	if req.CodexTelemetry != nil {
		if req.Harness != "Codex" || req.Telemetry != nil {
			return Result{}, errors.New("invalid Codex ACP telemetry selection")
		}
		if key != "" {
			target := req.CodexTelemetry
			digest := sha256.Sum256([]byte(target.Home + "\x00" + target.Config.Endpoint + "\x00" + target.Token))
			key = fmt.Sprintf("%s\x00codex-otel:%x", key, digest)
		}
	}
	var session *acpChatSession
	var reused bool
	if strings.HasPrefix(req.FollowUp, "/") {
		session, err = p.acquireCommandSession(key, strings.TrimPrefix(strings.Fields(req.FollowUp)[0], "/"))
		reused = err == nil
	} else {
		session, reused, err = p.acquireConfigured(ctx, key, req.Harness, req.NativePath, req.Directory, req.ResumeSessionID, req.Model, meta, req.CodexTelemetry, req.Telemetry)
	}
	if err != nil {
		return Result{}, err
	}
	healthy := false
	defer func() { p.release(key, session, healthy) }()
	session.client.setUpdates(emit)
	defer session.client.setUpdates(nil)
	resumed := !reused && session.resumed
	if !reused && session.resumeErr != nil {
		p.log.Error(session.resumeErr, "resume ACP session", "harness", req.Harness)
	}
	prompt := req.Text
	if (reused || resumed) && req.FollowUp != "" {
		prompt = req.FollowUp
	}
	// Provider commands must be advertised and sent verbatim.
	if strings.HasPrefix(req.FollowUp, "/") {
		command := strings.TrimPrefix(strings.Fields(req.FollowUp)[0], "/")
		if !reused || !session.client.supports(command) {
			healthy = reused
			return Result{}, ErrCommandUnavailable
		}
		prompt = req.FollowUp
	}
	if onStart != nil {
		onStart(Start{Reused: reused, Resumed: resumed})
	}
	response, err := session.prompt(ctx, prompt)
	session.client.setUpdates(nil)
	commands, usage := session.client.metadata()
	result := Result{
		SessionID:      string(session.id),
		SessionReused:  reused,
		SessionResumed: resumed,
		Commands:       commands,
		Context:        usage,
	}
	if err != nil {
		return result, fmt.Errorf("ACP prompt: %w", err)
	}
	healthy = ctx.Err() == nil
	result.Usage = response.Usage
	result.StopReason = string(response.StopReason)
	return result, nil
}
