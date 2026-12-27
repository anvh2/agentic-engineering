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

type Pool struct {
	mu       sync.Mutex
	sessions map[string]*acpChatSession
	// live holds the turn running in each approval scope, so the Owner can
	// send another message into it (see Steer).
	live        map[string]*liveTurn
	owned       map[*acpChatSession]struct{}
	idleTimeout time.Duration
	starting    map[string]bool
	closed      bool
	closeOnce   sync.Once
	closeErr    error
	pending     sync.WaitGroup
	runs        sync.WaitGroup
	timers      sync.WaitGroup
	log         logr.Logger
	resolver    Resolver

	approvals       approvals
	approvalTimeout time.Duration
}

// SetApprovalTimeout bounds how long one permission request waits for the
// Owner. Zero keeps DefaultApprovalTimeout.
func (p *Pool) SetApprovalTimeout(timeout time.Duration) { p.approvalTimeout = timeout }

// RespondPermission delivers the Owner's decision to the pending adapter
// request id. The decision must come from the conversation scope that the
// request was raised in and must name an option the adapter offered.
func (p *Pool) RespondPermission(scope, id, option string) error {
	if scope == "" || id == "" || option == "" {
		return ErrApprovalNotPending
	}
	return p.approvals.respond(scope, id, option)
}

// RespondDecision delivers the Owner's answer to the pending Decision form
// id, under the same scope rule as RespondPermission. The answer must fit
// the form the adapter asked.
func (p *Pool) RespondDecision(scope, id string, answer DecisionAnswer) error {
	if scope == "" || id == "" {
		return ErrApprovalNotPending
	}
	return p.approvals.respond(scope, id, answer)
}

type Resolver interface {
	Resolve(ctx context.Context, harness, cliPath string) (acpadapter.Launch, error)
}

func (p *Pool) SetResolver(r Resolver) { p.resolver = r }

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
	return adapterLaunch{
		Executable: launch.Executable,
		Args:       launch.Args,
		Env:        launch.Env,
		SearchPath: filepath.Dir(nativePath) + string(os.PathListSeparator) + agent.ResolvedPATH(),
	}, nil
}

type acpChatSession struct {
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
	// support is what a prompt may carry besides text; steering tells
	// whether the adapter takes a prompt while another one runs.
	support  promptSupport
	steering bool
	// bootstrapped tells whether the session has had its opening context:
	// a resumed session has, a new one gets it with its first message.
	bootstrapped bool
}

func (s *acpChatSession) close() error {
	s.once.Do(func() {
		if s.shutdown != nil {
			s.closeErr = s.shutdown()
		}
	})
	return s.closeErr
}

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
	if name == "CODEX" {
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

func startConfiguredACPSession(ctx context.Context, launch adapterLaunch, name, directory, resumeID, model string, meta map[string]any, environment func() (map[string]string, func()), tools func() (MCPServer, func()), telemetry ...*agent.ClaudeTelemetry) (_ *acpChatSession, err error) {
	if err := agent.NativeLaunchAllowed(); err != nil {
		return nil, err
	}
	revoke := func() {}
	if environment != nil {
		extra, release := environment()
		if release != nil {
			revoke = release
		}
		if dir := extra["PATH"]; dir != "" {
			launch.SearchPath = dir + string(os.PathListSeparator) + launch.SearchPath
		}
		launch.Env = mergeEnv(launch.Env, extra)
		defer func() {
			if err != nil {
				revoke()
			}
		}()
	}
	cmd := exec.Command(launch.Executable, launch.Args...)
	cmd.Dir = directory
	env, err := claudeProcessEnvironment(name, launch.SearchPath, telemetry...)
	if err != nil {
		return nil, err
	}
	for key, value := range launch.Env {
		env[key] = value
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
		defer revoke()
		var closeErr error
		tree.Remember()
		killErr := agent.KillTree(cmd.Process.Pid)
		killed := killErr == nil
		if killErr != nil && !errors.Is(killErr, syscall.EPERM) {
			closeErr = errors.Join(closeErr, fmt.Errorf("kill ACP adapter: %w", killErr))
		}
		closeErr = errors.Join(closeErr, closeACPStream(stdin, "stdin"))
		closeErr = errors.Join(closeErr, closeACPStream(stdout, "stdout"))
		waitErr := cmd.Wait()
		var exitErr *exec.ExitError
		exitedByKill := killed && errors.As(waitErr, &exitErr)
		if waitErr != nil && !exitedByKill {
			closeErr = errors.Join(closeErr, fmt.Errorf("wait for ACP adapter: %w", waitErr))
		}
		tree.End()
		if session.conn != nil {
			<-session.conn.Done()
		}
		return closeErr
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, session.close())
		}
	}()
	session.conn = acp.NewClientSideConnection(session.client, stdin, stdout)
	session.conn.SetLogger(connectionLogger())
	init, err := session.conn.Initialize(ctx, acp.InitializeRequest{ProtocolVersion: acp.ProtocolVersionNumber, ClientCapabilities: clientCapabilities})
	if err != nil {
		return nil, acpadapter.NewError(name, acpadapter.KindProtocol, fmt.Errorf("ACP initialize: %w", err))
	}
	if init.ProtocolVersion != acp.ProtocolVersionNumber {
		return nil, acpadapter.NewError(name, acpadapter.KindProtocol, errors.New("unsupported ACP protocol"))
	}
	session.support = promptSupport{image: init.AgentCapabilities.PromptCapabilities.Image, embedded: init.AgentCapabilities.PromptCapabilities.EmbeddedContext}
	session.steering = steeringSupported(init)
	servers := []acp.McpServer{}
	if tools != nil && init.AgentCapabilities.McpCapabilities.Http {
		server, release := tools()
		revokeEnvironment := revoke
		revoke = func() {
			release()
			revokeEnvironment()
		}
		servers = append(servers, server.http())
	}
	if resumeID != "" && init.AgentCapabilities.SessionCapabilities.Resume != nil {
		request := acp.ResumeSessionRequest{
			SessionId:  acp.SessionId(resumeID),
			Cwd:        directory,
			McpServers: servers,
			Meta:       meta,
		}
		if resumed, err := session.conn.ResumeSession(ctx, request); err == nil {
			selectErr := selectSessionModel(ctx, session.conn, name, request.SessionId, model, resumed.ConfigOptions)
			if selectErr == nil {
				session.id, session.resumed, session.bootstrapped = request.SessionId, true, true
				return session, nil
			}
			if !errors.Is(selectErr, ErrModelSelectionUnavailable) {
				return nil, selectErr
			}
			session.resumeErr = fmt.Errorf("ACP resume session: %w", selectErr)
		} else {
			session.resumeErr = fmt.Errorf("ACP resume session: %w", err)
		}
	}
	created, err := session.conn.NewSession(ctx, acp.NewSessionRequest{Cwd: directory, McpServers: servers, Meta: meta})
	if err != nil {
		return nil, fmt.Errorf("ACP new session: %w", err)
	}
	session.id = created.SessionId
	if err := selectSessionModel(ctx, session.conn, name, session.id, model, created.ConfigOptions); err != nil {
		return nil, err
	}
	return session, nil
}

func (p *Pool) acquireConfigured(ctx context.Context, key, name, nativePath, directory, resumeID, model string, meta map[string]any, environment func() (map[string]string, func()), tools func() (MCPServer, func()), telemetry ...*agent.ClaudeTelemetry) (*acpChatSession, bool, error) {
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
		session, err = startConfiguredACPSession(ctx, launch, name, directory, resumeID, model, meta, environment, tools, telemetry...)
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
	p.pending.Wait()
	p.timers.Wait()
	p.runs.Wait()
	return closeErr
}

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
	Harness         string
	NativePath      string
	Directory       string
	Text            string
	Conversation    string
	FollowUp        string
	ResumeSessionID string
	Model           string
	Launch          agent.LaunchConfig
	Telemetry       *agent.ClaudeTelemetry `json:"-"`
	// Attachments follow the text in the prompt (see promptBlocks).
	Attachments []Attachment `json:"-"`
	// ApprovalScope names the conversation allowed to answer this turn's
	// permission requests. Empty disables interactive approval.
	ApprovalScope string `json:"-"`
	// Environment adds variables to a newly started adapter process (a PATH
	// entry is prepended to the search path) and
	// returns a release function run when that process ends. It is not
	// called when an existing session is reused.
	Environment func() (map[string]string, func()) `json:"-"`
	// Tools names the MCP server a new native session gets besides its own.
	// Its release function also runs when the process ends. It is not called
	// for a reused session or an adapter that takes no HTTP servers.
	Tools func() (MCPServer, func()) `json:"-"`
}

// MCPServer is an HTTP MCP server with a bearer credential.
type MCPServer struct {
	Name, URL, Token string
}

func (s MCPServer) http() acp.McpServer {
	return acp.McpServer{
		Http: &acp.McpServerHttpInline{
			Name:    s.Name,
			Type:    "http",
			Url:     s.URL,
			Headers: []acp.HttpHeader{{Name: "Authorization", Value: "Bearer " + s.Token}},
		},
	}
}

func mergeEnv(base, extra map[string]string) map[string]string {
	if len(extra) == 0 {
		return base
	}
	merged := make(map[string]string, len(base)+len(extra))
	for key, value := range base {
		merged[key] = value
	}
	for key, value := range extra {
		if key == "PATH" {
			continue
		}
		merged[key] = value
	}
	return merged
}

// sessionMeta carries a Claude launch's flag settings and denied tools to
// claude-agent-acp, which passes them to the Claude Agent SDK for the
// session. Its own defaults (setting sources, permission handling) stay.
func sessionMeta(harness string, launch agent.LaunchConfig) (map[string]any, error) {
	native := launch.Native()
	if len(launch.ExcludedSkills) > 0 && (harness != "CLAUDE" || len(native.SkillOverrides) == 0) {
		return nil, fmt.Errorf("%w: %s skill exclusions over ACP", agent.ErrLaunchOverrideUnsupported, agent.Kind(harness).Label())
	}
	if harness != "CLAUDE" {
		return nil, nil
	}
	options := map[string]any{}
	if settings := native.ClaudeSettings(); !settings.Empty() {
		options["settings"] = settings
	}
	if len(native.DisallowedTools) > 0 {
		options["disallowedTools"] = native.DisallowedTools
	}
	if len(options) == 0 {
		return nil, nil
	}
	return map[string]any{"claudeCode": map[string]any{"options": options}}, nil
}

type Start struct {
	Reused  bool
	Resumed bool
	// SessionID is the native session the turn runs in, known before the
	// prompt is sent.
	SessionID string
}

type Result struct {
	SessionID      string
	SessionReused  bool
	SessionResumed bool
	Commands       []acp.AvailableCommand
	// Usage is the prompt response's token count for this turn.
	Usage *acp.Usage
	// Context is the session's latest context report; CostCurrent tells
	// whether its cumulative cost was reported during this turn, so a cost
	// left from an earlier turn is not taken as this turn's.
	Context     *acp.SessionUsageUpdate
	CostCurrent bool
	StopReason  string
	Approval    ApprovalSummary
}

var (
	ErrCommandUnavailable = errors.New("command unavailable in current ACP session")
	// ErrNoLiveTurn means no turn is running in the conversation, so a
	// message is sent as a turn of its own.
	ErrNoLiveTurn = errors.New("no turn is running in this conversation")
	// ErrSteeringUnsupported means the adapter does not take a message while
	// a turn runs.
	ErrSteeringUnsupported = errors.New("the agent does not take messages while it works")
)

// commandWait bounds how long a new or resumed session is given to list its
// commands before a slash command is sent.
const commandWait = 2 * time.Second

// slashCommand returns the command name a follow-up starts with, or "".
func slashCommand(text string) string {
	fields := strings.Fields(text)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return ""
	}
	return strings.TrimPrefix(fields[0], "/")
}

// steeringSupported reads whether the adapter takes a prompt while another
// one runs: claude-agent-acp says so with promptQueueing, codex-acp with its
// steering extension.
func steeringSupported(init acp.InitializeResponse) bool {
	flag := func(meta map[string]any, group, key string) bool {
		values, ok := meta[group].(map[string]any)
		if !ok {
			return false
		}
		enabled, ok := values[key].(bool)
		return ok && enabled
	}
	return flag(init.AgentCapabilities.Meta, "claudeCode", "promptQueueing") || flag(init.Meta, "steering", "supported")
}

// liveTurn is a running turn that takes more messages from the Owner. Each
// one is another prompt in the same native session; the adapter queues it or
// steers the running turn with it. The turn ends after all of them.
type liveTurn struct {
	ctx     context.Context
	session *acpChatSession
	steers  sync.WaitGroup
	closed  bool // guarded by Pool.mu
}

func (p *Pool) openTurn(ctx context.Context, scope string, session *acpChatSession) *liveTurn {
	if scope == "" {
		return nil
	}
	turn := &liveTurn{ctx: ctx, session: session}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.live == nil {
		p.live = make(map[string]*liveTurn)
	}
	p.live[scope] = turn
	return turn
}

// closeTurn refuses further messages and waits for those already sent.
func (p *Pool) closeTurn(scope string, turn *liveTurn) {
	if turn == nil {
		return
	}
	p.mu.Lock()
	turn.closed = true
	if p.live[scope] == turn {
		delete(p.live, scope)
	}
	p.mu.Unlock()
	turn.steers.Wait()
}

// Steer sends a message into the turn running in scope. It returns once the
// adapter was handed the message; what the agent does with it streams into
// the running turn, which ends only after it.
func (p *Pool) Steer(scope, text string, attachments []Attachment) error {
	if scope == "" || (strings.TrimSpace(text) == "" && len(attachments) == 0) {
		return ErrNoLiveTurn
	}
	p.mu.Lock()
	turn := p.live[scope]
	if turn == nil || turn.closed {
		p.mu.Unlock()
		return ErrNoLiveTurn
	}
	if !turn.session.steering {
		p.mu.Unlock()
		return ErrSteeringUnsupported
	}
	turn.steers.Add(1)
	p.mu.Unlock()
	session := turn.session
	go func() {
		defer turn.steers.Done()
		_, err := session.conn.Prompt(turn.ctx, acp.PromptRequest{SessionId: session.id, Prompt: promptBlocks(text, attachments, session.support)})
		if err != nil && turn.ctx.Err() == nil {
			p.log.Error(err, "send a message into the running ACP turn")
			session.client.notify("A message sent during this turn was not delivered to the agent.")
		}
	}()
	return nil
}

const cancelGrace = 2 * time.Second

func (s *acpChatSession) prompt(ctx context.Context, blocks []acp.ContentBlock) (acp.PromptResponse, error) {
	promptCtx, cancelPrompt := context.WithCancelCause(context.WithoutCancel(ctx))
	defer cancelPrompt(nil)
	returned := make(chan struct{})
	defer close(returned)
	stop := context.AfterFunc(ctx, func() {
		s.client.stopTurn()
		cancelPrompt(context.Cause(ctx))
		select {
		case <-returned:
		case <-time.After(cancelGrace):
			_ = s.close()
		}
	})
	defer stop()
	response, err := s.conn.Prompt(promptCtx, acp.PromptRequest{
		SessionId: s.id,
		Prompt:    blocks,
	})
	// The adapter may answer a cancelled prompt with stopReason "cancelled"
	// instead of an error. A stopped turn still ends with the stop's cause.
	if err == nil && ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	return response, err
}

func (p *Pool) Run(ctx context.Context, req Prompt, emit func(Update), onStart func(Start)) (Result, error) {
	meta, err := sessionMeta(req.Harness, req.Launch)
	if err != nil {
		return Result{}, err
	}
	key := acpPoolKey(req.Harness, req.NativePath, req.Directory, req.Conversation, req.Model)
	if key != "" {
		key += "\x00launch:" + req.Launch.Fingerprint()
	}
	if req.Telemetry != nil {
		if _, err := claudeProcessEnvironment(req.Harness, "", req.Telemetry); err != nil {
			return Result{}, err
		}
		if key != "" {
			digest := sha256.Sum256([]byte(req.Telemetry.Endpoint + "\x00" + req.Telemetry.Token))
			key = fmt.Sprintf("%s\x00otel:%x", key, digest)
		}
	}
	// A slash command runs in the conversation's session: the live one, or
	// the one resumed or started for it.
	session, reused, err := p.acquireConfigured(ctx, key, req.Harness, req.NativePath, req.Directory, req.ResumeSessionID, req.Model, meta, req.Environment, req.Tools, req.Telemetry)
	if err != nil {
		return Result{}, err
	}
	healthy := false
	defer func() { p.release(key, session, healthy) }()
	resumed := !reused && session.resumed
	if !reused && session.resumeErr != nil {
		p.log.Error(session.resumeErr, "resume ACP session", "harness", req.Harness)
	}
	prompt := req.Text
	command := slashCommand(req.FollowUp)
	switch {
	case command != "":
		if !session.client.awaitCommand(ctx, command, commandWait) {
			healthy = ctx.Err() == nil
			return Result{SessionID: string(session.id), SessionReused: reused, SessionResumed: resumed}, ErrCommandUnavailable
		}
		prompt = req.FollowUp
	case session.bootstrapped && req.FollowUp != "":
		prompt = req.FollowUp
	default:
		// The opening context goes with this message.
		session.bootstrapped = true
	}
	if onStart != nil {
		onStart(Start{Reused: reused, Resumed: resumed, SessionID: string(session.id)})
	}
	session.client.attachApprovals(&p.approvals, p.approvalTimeout)
	session.client.beginPrompt(session.id, emit, req.ApprovalScope)
	turn := p.openTurn(ctx, req.ApprovalScope, session)
	response, err := session.prompt(ctx, promptBlocks(prompt, req.Attachments, session.support))
	p.closeTurn(req.ApprovalScope, turn)
	approval := session.client.endPrompt()
	commands, usage, costCurrent := session.client.metadata()
	result := Result{
		SessionID:      string(session.id),
		SessionReused:  reused,
		SessionResumed: resumed,
		Commands:       commands,
		Context:        usage,
		CostCurrent:    costCurrent,
		Approval:       approval,
		// A stopped turn can still answer with what it spent.
		Usage:      response.Usage,
		StopReason: string(response.StopReason),
	}
	if err != nil {
		return result, fmt.Errorf("ACP prompt: %w", err)
	}
	healthy = ctx.Err() == nil
	return result, nil
}
