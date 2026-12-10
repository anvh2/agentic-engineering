package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// PersistentCodex uses Codex's documented app-server stdio protocol. It is
// selected only by the Director's opt-in setting; the per-turn exec adapter
// remains the fallback before any turn has been accepted by app-server.
type PersistentCodex struct {
	Credential func(string) (string, error)
	Release    func(string)
	Fallback   CodexAdapter
	Idle       time.Duration
	Grace      time.Duration

	once sync.Once
	pool sessionPool[*codexSession]
}

func (*PersistentCodex) Kind() Kind { return Codex }

// Run executes one turn through app-server. Only a process that was gone before
// the turn was sent falls back to per-turn exec; a turn app-server may have
// started is never replayed.
func (p *PersistentCodex) Run(ctx context.Context, spec TurnSpec, emit func(Event)) (TurnResult, error) {
	if spec.SessionID == "" || p.Credential == nil {
		return p.fallback(ctx, spec, emit, "no_session_identity")
	}
	s, err := p.session(ctx, spec)
	if errors.Is(err, ErrSessionBusy) {
		return TurnResult{Transport: TransportPersistent}, err
	}
	if err != nil {
		return p.fallback(ctx, spec, emit, "start_failed")
	}
	reused := s.served.Add(1) > 1
	result, err := s.turn(ctx, spec, emit)
	result.ProcessReused = reused
	if errors.Is(err, errBeforeTurn) {
		p.pools().evict(spec.SessionID, s)
		return p.fallback(ctx, spec, emit, "process_gone_before_turn")
	}
	result.Transport = TransportPersistent
	if err != nil || !s.alive() {
		p.pools().evict(spec.SessionID, s)
		return result, err
	}
	p.pools().idle(spec.SessionID, s, p.idle())
	return result, nil
}

func (p *PersistentCodex) fallback(ctx context.Context, spec TurnSpec, emit func(Event), reason string) (TurnResult, error) {
	result, err := p.Fallback.Run(ctx, spec, emit)
	result.Transport, result.FallbackReason = TransportFallback, reason
	return result, err
}

func (p *PersistentCodex) idle() time.Duration {
	if p.Idle > 0 {
		return p.Idle
	}
	return DefaultSessionIdle
}

func (p *PersistentCodex) grace() time.Duration {
	if p.Grace > 0 {
		return p.Grace
	}
	return DefaultGrace
}

func (p *PersistentCodex) pools() *sessionPool[*codexSession] {
	p.once.Do(func() {
		p.pool.stop = func(id string, s *codexSession) {
			s.close(p.grace())
			if p.Release != nil {
				p.Release(id)
			}
		}
	})
	return &p.pool
}

func (p *PersistentCodex) session(ctx context.Context, spec TurnSpec) (*codexSession, error) {
	fingerprint := sessionFingerprint(spec)
	reusable := func(s *codexSession) bool {
		return s.fingerprint == fingerprint && (spec.NativeSessionID == "" || spec.NativeSessionID == s.threadID)
	}
	return p.pools().acquire(spec.SessionID, reusable, func(previous *codexSession) (*codexSession, error) {
		if previous != nil && spec.NativeSessionID == "" {
			spec.NativeSessionID = previous.threadID
		}
		credential, err := p.Credential(spec.SessionID)
		if err != nil {
			return nil, err
		}
		started, err := startCodexSession(ctx, spec, credential, fingerprint, p.grace())
		if err != nil && p.Release != nil {
			p.Release(spec.SessionID)
		}
		return started, err
	})
}

// Evict stops a session's process and revokes its credential.
func (p *PersistentCodex) Evict(id string) { p.pools().evictID(id) }

// Close stops every process; the runner calls it on shutdown.
func (p *PersistentCodex) Close() { p.pools().closeAll() }

// Live reports how many processes are kept alive.
func (p *PersistentCodex) Live() int { return p.pools().live() }

type codexRPC struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

type codexSession struct {
	fingerprint string
	threadID    string
	model       string
	effort      string
	credential  string
	grace       time.Duration
	process     *nativeProcess
	stdin       io.WriteCloser
	cleanup     func() error
	tail        *tailBuffer
	done        chan struct{}
	exit        int
	exitErr     error
	degraded    string
	// homes are the Codex homes that can hold the thread's session record.
	homes []string

	turnMu  sync.Mutex
	served  atomic.Int64 // turns handed to this process
	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan codexRPC
	handler func(codexRPC)
}

// codexServerArgs launches the app-server with the same MCP grant and launch
// profile as a per-turn exec.
func codexServerArgs(spec TurnSpec) []string {
	args := []string{"app-server", "--listen", "stdio://",
		"-c", "mcp_servers." + MCPServerName + ".url=" + strconv.Quote(spec.MCPURL),
		"-c", "mcp_servers." + MCPServerName + ".bearer_token_env_var=" + strconv.Quote(TokenEnv),
		"-c", "mcp_servers." + MCPServerName + ".default_tools_approval_mode=\"approve\""}
	return append(args, spec.Launch.Native().CodexConfig...)
}

func startCodexSession(ctx context.Context, spec TurnSpec, credential, fingerprint string, grace time.Duration) (_ *codexSession, err error) {
	if _, err := CodexArgs(spec); err != nil { // validate the same native boundary as per-turn exec
		return nil, err
	}
	args := codexServerArgs(spec)
	files := append([]*os.File(nil), spec.LeaseFiles...)
	env := map[string]string{TokenEnv: credential}
	degraded := ""
	var cleanup func() error
	cleanupOnError := true
	if spec.CodexTelemetry != nil {
		target := spec.CodexTelemetry
		profile, lease, release, stageErr := StageLeasedCodexTelemetryProfile(target.Home, target.Config, target.Token)
		if stageErr != nil {
			degraded = TelemetryProfileUnavailable
		} else {
			args = append([]string{"--profile", profile}, args...)
			files = append(files, lease)
			env["CODEX_HOME"] = target.Home
			cleanup = release
		}
	}
	defer func() {
		if err != nil && cleanupOnError && cleanup != nil {
			err = errors.Join(err, cleanup())
		}
	}()
	launch := spec
	launch.Token = credential
	if err := NativeLaunchAllowed(); err != nil {
		return nil, err
	}
	cmd := exec.Command(spec.Binary.Path, args...)
	cmd.Dir, cmd.Env, cmd.ExtraFiles = spec.Workdir, TurnEnv(launch, env), files
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	s := &codexSession{fingerprint: fingerprint, credential: credential, grace: grace, stdin: stdin,
		cleanup: cleanup, tail: &tailBuffer{max: StderrTailBytes}, done: make(chan struct{}),
		pending: map[int64]chan codexRPC{}, degraded: degraded, homes: CodexHomes(env["CODEX_HOME"])}
	cmd.Stderr = s.tail
	process, err := startProcess(cmd)
	if err != nil {
		return nil, errors.Join(err, stdin.Close())
	}
	cleanupOnError = false
	s.process = process
	go s.read()
	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var response struct {
		Model           string `json:"model"`
		ReasoningEffort string `json:"reasoningEffort"`
		Thread          struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := s.call(startup, "initialize", map[string]any{"clientInfo": map[string]string{
		"name": "agentic_engineering", "title": "Agentic Engineering", "version": "2"}}, nil); err != nil {
		s.close(grace)
		return nil, fmt.Errorf("Codex initialize: %w", err)
	}
	if err := s.notify(startup, "initialized", map[string]any{}); err != nil {
		s.close(grace)
		return nil, err
	}
	method := "thread/start"
	params := map[string]any{"cwd": spec.Workdir, "sandbox": "workspace-write", "approvalPolicy": "on-request"}
	if spec.Model != "" {
		params["model"] = spec.Model
	}
	if spec.Effort != "" {
		params["config"] = map[string]string{"model_reasoning_effort": spec.Effort}
	}
	if spec.Instructions != "" {
		params["developerInstructions"] = spec.Instructions
	}
	if spec.NativeSessionID != "" {
		method = "thread/resume"
		params = map[string]any{"threadId": spec.NativeSessionID, "cwd": spec.Workdir, "sandbox": "workspace-write", "approvalPolicy": "on-request", "excludeTurns": true}
		if spec.Model != "" {
			params["model"] = spec.Model
		}
		if spec.Effort != "" {
			params["config"] = map[string]string{"model_reasoning_effort": spec.Effort}
		}
	}
	if err := s.call(startup, method, params, &response); err != nil {
		s.close(grace)
		return nil, fmt.Errorf("Codex %s: %w", method, err)
	}
	if response.Thread.ID == "" || spec.NativeSessionID != "" && response.Thread.ID != spec.NativeSessionID {
		s.close(grace)
		return nil, errors.New("Codex thread identity mismatch")
	}
	s.threadID = response.Thread.ID
	s.model = response.Model
	s.effort = response.ReasoningEffort
	return s, nil
}

func (s *codexSession) read() {
	readErr := readLines(s.process.stdout, func(line []byte) {
		line = redactLine(line, s.credential)
		var message codexRPC
		if json.Unmarshal(line, &message) != nil {
			return
		}
		if message.Method != "" && len(message.ID) != 0 {
			// App-server requests need explicit Human handling. This transport
			// never turns an approval request into an implicit approval.
			// This goroutine also drains the harness's output, so a reply the
			// harness does not read must not hold it.
			reply, cancel := context.WithTimeout(context.Background(), s.grace)
			_ = s.write(reply, map[string]any{"id": json.RawMessage(message.ID), "error": map[string]any{
				"code": -32000, "message": "approval unavailable in unattended execution"}})
			cancel()
		}
		if len(message.ID) > 0 && message.Method == "" {
			var id int64
			if json.Unmarshal(message.ID, &id) == nil {
				s.mu.Lock()
				pending := s.pending[id]
				delete(s.pending, id)
				s.mu.Unlock()
				if pending != nil {
					pending <- message
				}
			}
			return
		}
		s.mu.Lock()
		h := s.handler
		s.mu.Unlock()
		if h != nil {
			h(message)
		}
	})
	if readErr != nil {
		_ = s.process.kill()
		_, _ = io.Copy(io.Discard, s.process.stdout)
	}
	waitErr := s.process.wait()
	s.mu.Lock()
	s.exit = s.process.cmd.ProcessState.ExitCode()
	s.exitErr = errors.Join(waitErr, readErr)
	s.mu.Unlock()
	close(s.done)
}

// write sends one message. Writers queue behind each other; one whose ctx ends
// closes the input, which also releases the writer it waits for.
func (s *codexSession) write(ctx context.Context, message any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	return writeInput(ctx, &sharedInput{WriteCloser: s.stdin, mu: &s.writeMu}, append(data, '\n'))
}

// sharedInput serializes the messages several goroutines write to one input.
type sharedInput struct {
	io.WriteCloser
	mu *sync.Mutex
}

func (i *sharedInput) Write(data []byte) (int, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.WriteCloser.Write(data)
}

func (s *codexSession) notify(ctx context.Context, method string, params any) error {
	return s.write(ctx, map[string]any{"method": method, "params": params})
}

func (s *codexSession) call(ctx context.Context, method string, params any, result any) error {
	s.mu.Lock()
	s.nextID++
	id := s.nextID
	response := make(chan codexRPC, 1)
	s.pending[id] = response
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}()
	if err := s.write(ctx, map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return err
	}
	var reply codexRPC
	select {
	case reply = <-response:
	case <-s.done:
		// The reply may have been read before the process ended, and a select
		// between two ready channels is random (#148).
		select {
		case reply = <-response:
		default:
			return ErrSessionLost
		}
	case <-ctx.Done():
		return ctx.Err()
	}
	if len(reply.Error) != 0 && string(reply.Error) != "null" {
		return fmt.Errorf("%s rejected", method)
	}
	if result != nil && json.Unmarshal(reply.Result, result) != nil {
		return fmt.Errorf("invalid %s response", method)
	}
	return nil
}

func (s *codexSession) alive() bool {
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

func (s *codexSession) close(grace time.Duration) {
	s.process.tree.Remember()
	_ = s.stdin.Close()
	select {
	case <-s.done:
	case <-time.After(grace):
		_ = s.process.kill()
		<-s.done
	}
	if s.cleanup != nil {
		_ = s.cleanup()
		s.cleanup = nil
	}
}

func (s *codexSession) turn(ctx context.Context, spec TurnSpec, emit func(Event)) (TurnResult, error) {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if !s.alive() {
		return TurnResult{}, errBeforeTurn
	}
	state := newCodexTurnState(s.threadID, emit)
	state.result.NativeSessionID = s.threadID
	state.model = s.model
	s.mu.Lock()
	s.handler = state.observe
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.handler = nil
		s.mu.Unlock()
	}()
	state.emit("thread.started", map[string]any{"thread_id": s.threadID})
	if s.model != "" {
		state.emit("model.observed", map[string]any{"model": s.model})
	}
	if s.effort != "" {
		state.emit("effort.observed", map[string]any{"effort": s.effort})
	}
	params := map[string]any{"threadId": s.threadID, "input": []map[string]string{{"type": "text", "text": spec.Prompt}},
		"cwd": spec.Workdir, "approvalPolicy": "on-request", "sandboxPolicy": map[string]any{
			"type": "workspaceWrite", "writableRoots": append([]string(nil), spec.AddDirs...), "networkAccess": false}}
	if spec.Model != "" {
		params["model"] = spec.Model
	}
	var response struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if err := s.call(ctx, "turn/start", params, &response); err != nil {
		return state.snapshot(), err
	}
	if response.Turn.ID == "" {
		return state.snapshot(), errors.New("Codex turn identity missing")
	}
	state.setTurnID(response.Turn.ID)
	select {
	case <-state.finished:
		s.process.tree.Remember()
	case <-s.done:
		// turn/completed may have landed in the same instant the process ended,
		// and a select between two ready channels is random (#148).
		select {
		case <-state.finished:
		default:
			// The process died mid-turn: requests after its last usage update are
			// missing, so the usage derived so far is a lower bound (#125).
			return partialUsage(state.snapshot()), ErrSessionLost
		}
	case <-ctx.Done():
		interruptCtx, cancel := context.WithTimeout(context.Background(), s.grace)
		_ = s.call(interruptCtx, "turn/interrupt", map[string]string{"threadId": s.threadID, "turnId": response.Turn.ID}, nil)
		cancel()
		select {
		case <-state.finished:
		case <-s.done:
		case <-time.After(s.grace):
			_ = s.process.kill()
			<-s.done
		}
		state.mu.Lock()
		state.result.Interrupted = true
		state.mu.Unlock()
	}
	state.reconcileCommands(s.homes)
	result := state.snapshot()
	if result.Interrupted {
		result = partialUsage(result)
	}
	result.NativeSessionID = s.threadID
	result.TelemetryDegraded = s.degraded
	if result.NativeError == "" && result.ToolFailures > 0 && state.succeeded == 0 {
		result.NativeError = ErrCollaborationUnavailable
	}
	return result, nil
}

// partialUsage marks the usage of a turn that ended without its terminal
// report. The usage derived from the requests observed before the end is real,
// but requests after the last update are missing: it is a lower bound.
func partialUsage(result TurnResult) TurnResult {
	usage := make([]Usage, len(result.Usage))
	for i, u := range result.Usage {
		u.Partial = true
		usage[i] = u
	}
	result.Usage = usage
	return result
}

type codexTurnState struct {
	mu       sync.Mutex
	threadID string
	turnID   string
	// model is the effective model the app-server reported for the thread;
	// the turn's usage is attributed to it, never to the requested model.
	model     string
	buffered  []codexRPC
	emitEvent func(Event)
	seq       int
	result    TurnResult
	succeeded int
	finished  chan struct{}
	once      sync.Once
	completed bool
	usage     codexAppUsage
	// requests counts the usage updates that advanced the thread's total: one
	// per model response the app-server reported. See codexAppUsage.advance.
	requests int
	// streamed holds the command of every command the app-server reported this
	// turn, for reconciliation against the thread's session record.
	streamed []string
	// started is when the turn began; an interrupted turn is reconciled only
	// from a turn Codex recorded after it.
	started time.Time
}

func newCodexTurnState(threadID string, emit func(Event)) *codexTurnState {
	return &codexTurnState{threadID: threadID, emitEvent: emit, finished: make(chan struct{}), started: time.Now()}
}

func (s *codexTurnState) emit(kind string, body map[string]any) {
	if s.emitEvent == nil {
		return
	}
	body["type"] = kind
	data, err := json.Marshal(body)
	if err != nil {
		return
	}
	s.seq++
	s.emitEvent(Event{Seq: s.seq, Type: kind, NativeID: s.threadID, Raw: data})
}

// reconcileCommands adds commands the app-server did not report, read from the
// thread's session record, after a turn that completed or was interrupted. A
// lost turn (no completion and no interruption) is not assessed, and an
// interrupted turn is assessed only from a turn Codex recorded as aborted.
func (s *codexTurnState) reconcileCommands(homes []string) {
	s.mu.Lock()
	interrupted := s.result.Interrupted
	assessed := s.completed || interrupted
	scope := turnScope{Interrupted: interrupted, Started: s.started}
	streamed := append([]string(nil), s.streamed...)
	s.mu.Unlock()
	if !assessed {
		return
	}
	r := reconcileRollout(homes, s.threadID, streamed, scope)
	for _, command := range r.Missing {
		s.emit(EventCommandReconciled, command.eventBody())
	}
	s.mu.Lock()
	r.apply(&s.result)
	s.mu.Unlock()
}

func (s *codexTurnState) setTurnID(id string) {
	s.mu.Lock()
	s.turnID = id
	buffered := s.buffered
	s.buffered = nil
	for _, message := range buffered {
		s.apply(message)
	}
	s.mu.Unlock()
}

func (s *codexTurnState) observe(message codexRPC) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.turnID == "" {
		if len(s.buffered) < 256 {
			s.buffered = append(s.buffered, message)
		} else {
			s.result.NativeError = "Codex notification buffer exceeded"
		}
		return
	}
	s.apply(message)
}

func (s *codexTurnState) apply(message codexRPC) {
	if s.completed {
		return
	}
	var params struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
		Item     struct {
			ID               string          `json:"id"`
			Type             string          `json:"type"`
			Text             string          `json:"text"`
			Command          string          `json:"command"`
			AggregatedOutput string          `json:"aggregatedOutput"`
			ExitCode         *int            `json:"exitCode"`
			Status           string          `json:"status"`
			Server           string          `json:"server"`
			Tool             string          `json:"tool"`
			Error            json.RawMessage `json:"error"`
			Changes          json.RawMessage `json:"changes"`
		} `json:"item"`
		Turn struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"turn"`
		TokenUsage struct {
			Total codexAppCounters `json:"total"`
			Last  codexAppCounters `json:"last"`
		} `json:"tokenUsage"`
	}
	// The app-server schema requires threadId and a turn identity on every
	// turn-scoped notification. One without them, or naming another thread or
	// turn (a late notification from an earlier turn), is never attributed to
	// the turn in flight.
	if json.Unmarshal(message.Params, &params) != nil || params.ThreadID != s.threadID {
		return
	}
	id := params.TurnID
	if id == "" {
		id = params.Turn.ID
	}
	if id != s.turnID {
		return
	}
	switch message.Method {
	case "item/completed":
		item := map[string]any{"id": params.Item.ID, "status": params.Item.Status}
		switch params.Item.Type {
		case "agentMessage":
			item["type"], item["text"] = "agent_message", params.Item.Text
			s.result.FinalText = params.Item.Text
		case "commandExecution":
			item["type"], item["command"], item["aggregated_output"], item["exit_code"] = "command_execution", params.Item.Command, params.Item.AggregatedOutput, params.Item.ExitCode
			if params.Item.Status != "declined" {
				s.streamed = append(s.streamed, params.Item.Command)
			}
		case "fileChange":
			item["type"], item["changes"] = "file_change", params.Item.Changes
		case "mcpToolCall":
			item["type"], item["server"], item["tool"] = "mcp_tool_call", params.Item.Server, params.Item.Tool
			if params.Item.Server == MCPServerName {
				if params.Item.Status == "failed" || len(params.Item.Error) > 0 && string(params.Item.Error) != "null" {
					s.result.ToolFailures++
				} else {
					s.succeeded++
				}
			}
		default:
			return
		}
		s.emit("item.completed", map[string]any{"item": item})
	case "item/started":
		// A start is only evidence of when a tool began; the completion remains
		// the record of the call.
		item := map[string]any{"id": params.Item.ID}
		switch params.Item.Type {
		case "commandExecution":
			item["type"], item["command"] = "command_execution", params.Item.Command
		case "fileChange":
			item["type"] = "file_change"
		case "mcpToolCall":
			item["type"], item["server"], item["tool"] = "mcp_tool_call", params.Item.Server, params.Item.Tool
		default:
			return
		}
		s.emit("item.started", map[string]any{"item": item})
	case "thread/tokenUsage/updated":
		if s.result.UsageUnverified {
			return // later counters cannot repair the missing part of this turn
		}
		request, advanced := s.usage.advance(params.TokenUsage.Total, params.TokenUsage.Last)
		if !s.usage.add(params.TokenUsage.Total, params.TokenUsage.Last) {
			s.result.UsageUnverified = true
			s.emit("request.unverified", map[string]any{"reason": "counter_reset_or_invalid"})
			return
		}
		if advanced {
			s.requests++
			s.emit("request.observed", map[string]any{
				"id": fmt.Sprintf("%s#%d", s.turnID, s.requests), "ordinal": s.requests, "model": s.model,
				"input": request.counters.Input, "cached": request.counters.Cached, "cache_write": request.counters.CacheWrite,
				"output": request.counters.Output, "reasoning": request.counters.Reasoning, "reconciled": request.reconciled,
			})
		}
		if usage, ok := s.usage.result(); ok {
			usage.Model = s.model // empty when the app-server reported none
			s.result.Usage = []Usage{usage}
		}
	case "thread/compacted":
		s.emit(compactionEvent, map[string]any{"trigger": "native", "evidence": "OBSERVED"})
	case "turn/completed":
		if params.Turn.Status != "completed" {
			s.result.NativeError = "Codex turn " + params.Turn.Status
		}
		s.emit("turn.completed", map[string]any{"turn_id": s.turnID, "status": params.Turn.Status})
		s.completed = true
		s.once.Do(func() { close(s.finished) })
	}
}

func (s *codexTurnState) snapshot() TurnResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.result
}

type codexAppCounters struct {
	Input      int64 `json:"inputTokens"`
	Cached     int64 `json:"cachedInputTokens"`
	CacheWrite int64 `json:"cacheWriteInputTokens"`
	Output     int64 `json:"outputTokens"`
	Reasoning  int64 `json:"reasoningOutputTokens"`
}

type codexAppUsage struct {
	seen     bool
	previous codexAppCounters
	turn     codexAppCounters
}

func (a *codexAppUsage) add(total, last codexAppCounters) bool {
	valid := func(c codexAppCounters) bool {
		return c.Input >= 0 && c.Cached >= 0 && c.Cached <= c.Input && c.CacheWrite >= 0 && c.Output >= 0 && c.Reasoning >= 0
	}
	if !valid(total) || !valid(last) {
		return false
	}
	if !a.seen {
		a.seen, a.previous, a.turn = true, total, last
		return true
	}
	if total == a.previous { // duplicate notification
		return true
	}
	if total.Input < a.previous.Input || total.Cached < a.previous.Cached || total.CacheWrite < a.previous.CacheWrite ||
		total.Output < a.previous.Output || total.Reasoning < a.previous.Reasoning {
		return false
	}
	a.turn.Input += total.Input - a.previous.Input
	a.turn.Cached += total.Cached - a.previous.Cached
	a.turn.CacheWrite += total.CacheWrite - a.previous.CacheWrite
	a.turn.Output += total.Output - a.previous.Output
	a.turn.Reasoning += total.Reasoning - a.previous.Reasoning
	a.previous = total
	return true
}

// codexRequest is one model response of a turn as the usage updates show it.
type codexRequest struct {
	counters codexAppCounters
	// reconciled is true when the update's own last counters equal what the
	// total advanced by, so the figures are one response and nothing else.
	reconciled bool
}

// advance reports what a usage update adds to the turn before add applies it.
// Codex sends a thread/tokenUsage/updated notification after each model
// response (recorded AEP-08 Attempt 3: 28 updates, 28 responses, each total
// advancing by exactly its last counters). An update is a request only if it
// advances the total: a repeat is not. The first update of a turn counts its
// last counters, because its total includes earlier turns of the thread. A
// notification is never assumed to be a request by its name alone.
func (a *codexAppUsage) advance(total, last codexAppCounters) (codexRequest, bool) {
	if !a.seen {
		return codexRequest{counters: last, reconciled: true}, true
	}
	if total == a.previous {
		return codexRequest{}, false
	}
	delta := codexAppCounters{
		Input: total.Input - a.previous.Input, Cached: total.Cached - a.previous.Cached,
		CacheWrite: total.CacheWrite - a.previous.CacheWrite, Output: total.Output - a.previous.Output,
		Reasoning: total.Reasoning - a.previous.Reasoning,
	}
	return codexRequest{counters: delta, reconciled: delta == last}, true
}

func (a *codexAppUsage) result() (Usage, bool) {
	if !a.seen || a.turn.Cached > a.turn.Input {
		return Usage{}, false
	}
	usage := Usage{Provider: Codex, NormalizationVersion: NormalizationVersion,
		CacheRead: &a.turn.Cached, CacheWrite: &a.turn.CacheWrite,
		Output: &a.turn.Output, Reasoning: &a.turn.Reasoning}
	if a.turn.CacheWrite == 0 {
		uncached := a.turn.Input - a.turn.Cached
		usage.UncachedInput = &uncached
	}
	return usage, true
}
